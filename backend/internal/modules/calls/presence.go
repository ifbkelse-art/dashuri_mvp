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

// AwayTimeout (checklist #27, founder 3 Dec 2026): when a participant's app
// goes to the background it checks in once with away = true. Billing pauses
// at once (presence lost). If the participant is still away, or has stopped
// checking in, AwayTimeout later, the call ends ("participant_away") and is
// settled for the connected time only. Returning sooner resumes the call.
const AwayTimeout = 45 * time.Second

// EndParticipantAway is the end reason when AwayTimeout passes.
const EndParticipantAway = "participant_away"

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
	// AwaySince: start of the current away spell (app in the background);
	// nil while the app is in the foreground.
	AwaySince *time.Time
}

// AwayExpired reports whether a participant has been away (app in the
// background) for AwayTimeout. A participant who just goes silent (network
// lost, or the away check-in never arrived) is not counted here: billing
// pauses after PresenceTimeout and the call ends on StaleTimeout, as before.
func AwayExpired(ps []Presence, now time.Time) bool {
	for _, p := range ps {
		if p.AwaySince != nil && now.Sub(*p.AwaySince) >= AwayTimeout {
			return true
		}
	}
	return false
}

// HeartbeatEvents returns the events a check-in adds to the call timeline,
// given the participant's previous check-in (nil for the first).
//
//   - first check-in: the camera state;
//   - after a gap longer than PresenceTimeout: presence lost at the moment
//     the gap exceeded the timeout, presence back now;
//   - a camera change: the new camera state.
//   - away (app in the background): presence lost now, once per away spell;
//     back in the foreground: presence back now.
func HeartbeatEvents(callID, userID string, prev *Presence, videoOn, away bool, now time.Time) []ProviderEvent {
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
	lostAt := func(at time.Time) ProviderEvent {
		return ProviderEvent{EventID: id(EventPresenceLost, at), UserID: userID, Kind: EventPresenceLost, At: at}
	}
	okAt := func(at time.Time) ProviderEvent {
		return ProviderEvent{EventID: id(EventPresenceOK, at), UserID: userID, Kind: EventPresenceOK, At: at}
	}
	if prev == nil {
		out := []ProviderEvent{video(now)}
		if away {
			out = append(out, lostAt(now))
		}
		return out
	}
	var out []ProviderEvent
	wasAway := prev.AwaySince != nil
	switch {
	case wasAway && !away:
		out = append(out, okAt(now)) // back in the foreground
	case wasAway:
		// still away: already marked lost
	case now.Sub(prev.LastSeenAt) > PresenceTimeout:
		out = append(out, lostAt(prev.LastSeenAt.Add(PresenceTimeout)))
		if !away {
			out = append(out, okAt(now))
		}
	case away:
		out = append(out, lostAt(now)) // just went to the background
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
		if p.AwaySince != nil {
			continue // already marked lost when it went away
		}
		if now.Sub(p.LastSeenAt) > PresenceTimeout {
			out = append(out, MediaEvent{UserID: p.UserID, Kind: EventPresenceLost, At: p.LastSeenAt.Add(PresenceTimeout)})
		}
	}
	return out
}

// PresenceRequest is the body of POST /v1/calls/{callId}/presence.
type PresenceRequest struct {
	VideoOn bool `json:"video_on"`
	// Away: the app has gone to the background (checklist #27). Older apps
	// never send it.
	Away bool `json:"away"`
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
	prev, err := s.deps.Repo.TouchPresence(ctx, c.ID, p.UserID, in.VideoOn && !in.Away, in.Away, now)
	if err != nil {
		return mapErr(err)
	}
	for _, e := range HeartbeatEvents(c.ID, p.UserID, prev, in.VideoOn && !in.Away, in.Away, now) {
		if _, err := s.deps.Repo.InsertMediaEvent(ctx, c.ID, e); err != nil {
			return mapErr(err)
		}
	}
	// Apply pause/resume now rather than at the next sweep.
	return mapErr(s.evaluate(ctx, c.ID, now))
}
