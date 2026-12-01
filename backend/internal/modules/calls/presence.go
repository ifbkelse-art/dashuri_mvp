package calls

import (
	"context"
	"fmt"
	"time"

	"dashuri/backend/internal/platform/apperr"
	"dashuri/backend/internal/platform/auth"
)

// App presence for billing (production QA, 2 Dec 2026).
//
// Billing used only the video provider's view of who is in the call. When a
// phone loses its network, Stream can take a minute to notice, and the
// customer was charged for a frozen screen. Each app in a call now checks in
// every few seconds (POST /v1/calls/{callId}/presence) with whether its
// camera is on (app in the foreground and camera enabled). The billing
// timeline then also requires:
//
//   - each participant has checked in within PresenceTimeout (once that
//     participant has sent any check-in; older app builds never do, and keep
//     the provider-only rule);
//   - the host's camera is on (the timeline's existing track rule, now fed
//     by check-ins: the customer is not charged while the host's video is off
//     or the host app is in the background). The customer's own camera never
//     matters.
const PresenceTimeout = 15 * time.Second

// Presence event kinds stored in calls.media_events (synthetic, not from the
// provider): a participant stopped / resumed checking in.
const (
	EventPresenceLost = "presence_lost"
	EventPresenceOK   = "presence_ok"
)

// Presence is one participant's latest check-in for a call.
type Presence struct {
	UserID     string
	LastSeenAt time.Time
	VideoOn    bool
}

// HeartbeatEvents returns the events a check-in adds to the call timeline,
// given the participant's previous check-in (nil for the first).
//
//   - first check-in: the camera state;
//   - after a gap longer than PresenceTimeout: presence lost at the moment
//     the gap exceeded the timeout, presence back now;
//   - a camera change: the new camera state.
func HeartbeatEvents(callID, userID string, prev *Presence, videoOn bool, now time.Time) []ProviderEvent {
	id := func(kind string, at time.Time) string {
		return fmt.Sprintf("presence:%s:%s:%s:%d", callID, userID, kind, at.UnixNano())
	}
	video := func(at time.Time) ProviderEvent {
		kind := EventVideoUnpublished
		if videoOn {
			kind = EventVideoPublished
		}
		return ProviderEvent{EventID: id(kind, at), UserID: userID, Kind: kind, At: at}
	}
	if prev == nil {
		return []ProviderEvent{video(now)}
	}
	var out []ProviderEvent
	if now.Sub(prev.LastSeenAt) > PresenceTimeout {
		lost := prev.LastSeenAt.Add(PresenceTimeout)
		out = append(out,
			ProviderEvent{EventID: id(EventPresenceLost, lost), UserID: userID, Kind: EventPresenceLost, At: lost},
			ProviderEvent{EventID: id(EventPresenceOK, now), UserID: userID, Kind: EventPresenceOK, At: now},
		)
	}
	if videoOn != prev.VideoOn {
		out = append(out, video(now))
	}
	return out
}

// StalePresence returns presence-lost events for participants whose last
// check-in is older than PresenceTimeout at now (not stored: recomputed on
// every evaluation, so a check-in that arrives later simply ends the gap).
func StalePresence(ps []Presence, now time.Time) []MediaEvent {
	var out []MediaEvent
	for _, p := range ps {
		if now.Sub(p.LastSeenAt) > PresenceTimeout {
			out = append(out, MediaEvent{UserID: p.UserID, Kind: EventPresenceLost, At: p.LastSeenAt.Add(PresenceTimeout)})
		}
	}
	return out
}

// PresenceRequest is the body of POST /v1/calls/{callId}/presence.
type PresenceRequest struct {
	VideoOn bool `json:"video_on"`
}

// Heartbeat: POST /v1/calls/{callId}/presence — a participant's app is still
// in the call; video_on says whether its camera is on. 409 call_not_live
// once the call has ended (the app stops checking in).
func (s *Service) Heartbeat(ctx context.Context, p auth.Principal, callID string, in PresenceRequest) error {
	c, err := s.participantCall(ctx, p, callID)
	if err != nil {
		return err
	}
	if Terminal(c.Phase) || c.Phase == Requested || c.Phase == Ringing {
		return apperr.BusinessRule("call_not_live", "this call is not in progress")
	}
	now := s.now()
	prev, err := s.deps.Repo.TouchPresence(ctx, c.ID, p.UserID, in.VideoOn, now)
	if err != nil {
		return mapErr(err)
	}
	for _, e := range HeartbeatEvents(c.ID, p.UserID, prev, in.VideoOn, now) {
		if _, err := s.deps.Repo.InsertMediaEvent(ctx, c.ID, e); err != nil {
			return mapErr(err)
		}
	}
	// Apply pause/resume now rather than at the next sweep.
	return mapErr(s.evaluate(ctx, c.ID, now))
}
