package moderation

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"dashuri/backend/internal/platform/apperr"
	"dashuri/backend/internal/platform/auth"
)

// Strikes and automatic suspension (production moderation spec, 1 Dec 2026;
// docs/safety/MODERATION.md). Every moderation incident is one row in
// moderation.events, keyed by a dedupe key, so retries and repeated
// detections never count twice. Reaching the policy threshold (default 5
// active strikes) suspends the account through identity.accounts.status, the
// same state the auth middleware already enforces on every request.

// Incident sources.
const (
	SourceChat         = "chat"
	SourceInCallChat   = "in_call_chat"
	SourceArrivalPhoto = "arrival_photo"
	SourceVideoCall    = "video_call"
	SourceAdmin        = "admin"
)

// Incident is one moderation event to record.
type Incident struct {
	UserID      string
	Source      string
	Category    string
	RelatedType string // conversation | arrival_photo | call ("" when none)
	RelatedID   string
	DedupeKey   string
	Provider    string   // dictionary | stream | sightengine | staff
	Confidence  *float64 // 0–1
	Details     map[string]any
	Enforcement string // message_rejected | photo_rejected | call_ended | none
}

// IncidentOutcome is the result of recording an incident.
type IncidentOutcome struct {
	EventID       string `json:"event_id"`
	Recorded      bool   `json:"recorded"` // false: a duplicate of an earlier incident
	Strike        bool   `json:"strike"`
	ActiveStrikes int    `json:"active_strikes"`
	Threshold     int    `json:"threshold"`
	Suspended     bool   `json:"suspended"` // this incident suspended the account
}

// StrikePolicy is moderation.policy.
type StrikePolicy struct {
	SuspendThreshold int        `json:"suspend_threshold"`
	ChatStrikes      bool       `json:"chat_strikes"`
	PhotoStrikes     bool       `json:"photo_strikes"`
	VideoStrikes     bool       `json:"video_strikes"`
	UpdatedAt        *time.Time `json:"updated_at,omitempty"`
}

// ModerationEvent is one row of the admin history.
type ModerationEvent struct {
	ID             string         `json:"id"`
	UserID         string         `json:"user_id"`
	DisplayName    *string        `json:"display_name,omitempty"`
	Source         string         `json:"source"`
	Category       string         `json:"category"`
	RelatedType    *string        `json:"related_type,omitempty"`
	RelatedID      *string        `json:"related_id,omitempty"`
	Strike         bool           `json:"strike"`
	Provider       *string        `json:"provider,omitempty"`
	Confidence     *float64       `json:"confidence,omitempty"`
	Details        map[string]any `json:"details"`
	Enforcement    *string        `json:"enforcement,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
	ReversedAt     *time.Time     `json:"reversed_at,omitempty"`
	ReversedBy     *string        `json:"reversed_by,omitempty"`
	ReversalReason *string        `json:"reversal_reason,omitempty"`
}

// StrikeSummary is a user's strike state for the admin console.
type StrikeSummary struct {
	UserID           string     `json:"user_id"`
	DisplayName      *string    `json:"display_name,omitempty"`
	AccountStatus    string     `json:"account_status"`
	ActiveStrikes    int        `json:"active_strikes"`
	TotalEvents      int        `json:"total_events"`
	LastEventAt      *time.Time `json:"last_event_at,omitempty"`
	SuspendedAt      *time.Time `json:"suspended_at,omitempty"`
	SuspensionReason *string    `json:"suspension_reason,omitempty"`
}

// EventFilter narrows the event list.
type EventFilter struct {
	UserID string
	Source string
	Before *time.Time
	Limit  int
}

// BlockedTerm is one dictionary entry (admin only; never sent to clients).
type BlockedTerm struct {
	ID        string    `json:"id"`
	Term      string    `json:"term"`
	Match     string    `json:"match"`
	Category  string    `json:"category"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
}

// StrikeRepository persists strikes (postgres.StrikesRepo).
type StrikeRepository interface {
	// RecordIncident inserts the event once (dedupe key), counts a strike
	// when the policy says so, and suspends at the threshold, in one
	// transaction with the user's strike row locked.
	RecordIncident(ctx context.Context, in Incident, at time.Time) (IncidentOutcome, error)
	Policy(ctx context.Context) (StrikePolicy, error)
	UpdatePolicy(ctx context.Context, p StrikePolicy, by string, at time.Time) (StrikePolicy, error)
	Events(ctx context.Context, f EventFilter) ([]ModerationEvent, error)
	Summary(ctx context.Context, userID string) (StrikeSummary, error)
	FlaggedUsers(ctx context.Context, suspendedOnly bool, limit int) ([]StrikeSummary, error)
	ReverseEvent(ctx context.Context, eventID, by, reason string, at time.Time) (ModerationEvent, error)
	Unsuspend(ctx context.Context, userID, by, reason string, at time.Time) (StrikeSummary, error)
	Terms(ctx context.Context) ([]BlockedTerm, error)
	AddTerm(ctx context.Context, t BlockedTerm, by string) (BlockedTerm, error)
	SetTermEnabled(ctx context.Context, id string, enabled bool, by string) (BlockedTerm, error)
}

// Strike errors.
var (
	ErrEventNotFound   = errors.New("moderation: event not found")
	ErrAlreadyReversed = errors.New("moderation: event already reversed")
	ErrNotSuspended    = errors.New("moderation: account is not suspended")
	ErrTermExists      = errors.New("moderation: term already exists")
)

// RecordIncident records a moderation incident and applies the strike
// policy. When it suspends the account, the user's live calls are ended.
// Safe to call repeatedly with the same dedupe key.
func (s *Service) RecordIncident(ctx context.Context, in Incident) (IncidentOutcome, error) {
	if s.deps.Strikes == nil {
		return IncidentOutcome{}, errors.New("moderation: strikes not configured")
	}
	if in.UserID == "" || in.Source == "" || in.Category == "" || in.DedupeKey == "" {
		return IncidentOutcome{}, errors.New("moderation: incomplete incident")
	}
	out, err := s.deps.Strikes.RecordIncident(ctx, in, s.deps.Clock.Now())
	if err != nil {
		slog.ErrorContext(ctx, "moderation incident not recorded", "source", in.Source, "category", in.Category, "user_id", in.UserID, "err", err)
		return out, err
	}
	slog.InfoContext(ctx, "moderation incident", "source", in.Source, "category", in.Category, "user_id", in.UserID,
		"event_id", out.EventID, "new", out.Recorded, "strike", out.Strike, "active_strikes", out.ActiveStrikes, "suspended", out.Suspended)
	if out.Suspended {
		s.endLiveCalls(ctx, in.UserID)
	}
	return out, nil
}

// endLiveCalls ends every live call of a user who was just suspended.
func (s *Service) endLiveCalls(ctx context.Context, userID string) {
	if s.deps.Repo == nil || s.deps.Calls == nil {
		return
	}
	ids, err := s.deps.Repo.LiveCallIDs(ctx, userID)
	if err != nil {
		slog.ErrorContext(ctx, "suspension: list live calls failed", "user_id", userID, "err", err)
		return
	}
	for _, id := range ids {
		if err := s.deps.Calls.EndCallForModeration(ctx, id); err != nil {
			slog.ErrorContext(ctx, "suspension: end call failed", "call_id", id, "err", err)
		}
	}
}

func (s *Service) strikes() (StrikeRepository, error) {
	if s.deps.Strikes == nil {
		return nil, apperr.Unavailable("database_unavailable", "the database is not configured")
	}
	return s.deps.Strikes, nil
}

func mapStrikeErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrEventNotFound):
		return apperr.NotFound("moderation_event")
	case errors.Is(err, ErrAlreadyReversed):
		return apperr.Conflict("already_reversed", "this moderation event was already reversed")
	case errors.Is(err, ErrNotSuspended):
		return apperr.BusinessRule("not_suspended", "the account is not suspended")
	case errors.Is(err, ErrTermExists):
		return apperr.Conflict("term_exists", "this term is already in the list")
	case errors.Is(err, ErrSelfDecision):
		return apperr.Forbidden("self_review", "you cannot review your own moderation history")
	}
	if apperr.As(err) != nil {
		return err
	}
	return apperr.Internal(err)
}

// --- Admin operations (moderator/admin; handlers enforce roles) ---

// ListEvents: GET /v1/admin/moderation/events.
func (s *Service) ListEvents(ctx context.Context, f EventFilter) ([]ModerationEvent, error) {
	r, err := s.strikes()
	if err != nil {
		return nil, err
	}
	if f.UserID != "" && !isUUID(f.UserID) {
		return nil, validationError(map[string]string{"user_id": "invalid"})
	}
	switch f.Source {
	case "", SourceChat, SourceInCallChat, SourceArrivalPhoto, SourceVideoCall, SourceAdmin:
	default:
		return nil, validationError(map[string]string{"source": "invalid"})
	}
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	out, err := r.Events(ctx, f)
	return out, mapStrikeErr(err)
}

// UserStrikes: GET /v1/admin/moderation/users/{userId}.
func (s *Service) UserStrikes(ctx context.Context, userID string) (StrikeSummary, []ModerationEvent, error) {
	r, err := s.strikes()
	if err != nil {
		return StrikeSummary{}, nil, err
	}
	if !isUUID(userID) {
		return StrikeSummary{}, nil, apperr.NotFound("user")
	}
	sum, err := r.Summary(ctx, userID)
	if err != nil {
		return sum, nil, mapStrikeErr(err)
	}
	ev, err := r.Events(ctx, EventFilter{UserID: userID, Limit: 200})
	return sum, ev, mapStrikeErr(err)
}

// FlaggedUsers: GET /v1/admin/moderation/users?suspended=true|false.
func (s *Service) FlaggedUsers(ctx context.Context, suspendedOnly bool) ([]StrikeSummary, error) {
	r, err := s.strikes()
	if err != nil {
		return nil, err
	}
	out, err := r.FlaggedUsers(ctx, suspendedOnly, 200)
	return out, mapStrikeErr(err)
}

func cleanReason(reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	if len(reason) < 3 || len(reason) > 500 {
		return "", validationError(map[string]string{"reason": "3_to_500_characters"})
	}
	return reason, nil
}

// ReverseEvent: POST /v1/admin/moderation/events/{eventId}/reverse. Removes
// the strike (if any); it does not lift a suspension on its own (see
// Unsuspend). Staff cannot reverse their own events.
func (s *Service) ReverseEvent(ctx context.Context, p auth.Principal, eventID, reason string) (ModerationEvent, error) {
	r, err := s.strikes()
	if err != nil {
		return ModerationEvent{}, err
	}
	if !isUUID(eventID) {
		return ModerationEvent{}, apperr.NotFound("moderation_event")
	}
	reason, err = cleanReason(reason)
	if err != nil {
		return ModerationEvent{}, err
	}
	out, err := r.ReverseEvent(ctx, eventID, p.UserID, reason, s.deps.Clock.Now())
	return out, mapStrikeErr(err)
}

// Unsuspend: POST /v1/admin/moderation/users/{userId}/unsuspend (admin only).
func (s *Service) Unsuspend(ctx context.Context, p auth.Principal, userID, reason string) (StrikeSummary, error) {
	r, err := s.strikes()
	if err != nil {
		return StrikeSummary{}, err
	}
	if !isUUID(userID) {
		return StrikeSummary{}, apperr.NotFound("user")
	}
	if userID == p.UserID {
		return StrikeSummary{}, mapStrikeErr(ErrSelfDecision)
	}
	reason, err = cleanReason(reason)
	if err != nil {
		return StrikeSummary{}, err
	}
	out, err := r.Unsuspend(ctx, userID, p.UserID, reason, s.deps.Clock.Now())
	return out, mapStrikeErr(err)
}

// GetPolicy / UpdatePolicy: GET/PUT /v1/admin/moderation/policy (admin).
func (s *Service) GetPolicy(ctx context.Context) (StrikePolicy, error) {
	r, err := s.strikes()
	if err != nil {
		return StrikePolicy{}, err
	}
	out, err := r.Policy(ctx)
	return out, mapStrikeErr(err)
}

func (s *Service) UpdatePolicy(ctx context.Context, p auth.Principal, in StrikePolicy) (StrikePolicy, error) {
	r, err := s.strikes()
	if err != nil {
		return StrikePolicy{}, err
	}
	if in.SuspendThreshold < 1 || in.SuspendThreshold > 100 {
		return StrikePolicy{}, validationError(map[string]string{"suspend_threshold": "1_to_100"})
	}
	out, err := r.UpdatePolicy(ctx, in, p.UserID, s.deps.Clock.Now())
	return out, mapStrikeErr(err)
}

// Terms admin (admin only). OnTermsChanged refreshes this instance's cache.
func (s *Service) ListTerms(ctx context.Context) ([]BlockedTerm, error) {
	r, err := s.strikes()
	if err != nil {
		return nil, err
	}
	out, err := r.Terms(ctx)
	return out, mapStrikeErr(err)
}

func (s *Service) AddTerm(ctx context.Context, p auth.Principal, t BlockedTerm) (BlockedTerm, error) {
	r, err := s.strikes()
	if err != nil {
		return BlockedTerm{}, err
	}
	t.Term = strings.TrimSpace(strings.ToLower(t.Term))
	errs := map[string]string{}
	if len(t.Term) < 2 || len(t.Term) > 80 {
		errs["term"] = "2_to_80_characters"
	}
	if t.Match == "" {
		t.Match = "word"
	}
	if t.Match != "word" && t.Match != "phrase" && t.Match != "strong" {
		errs["match"] = "word_phrase_or_strong"
	}
	switch t.Category {
	case "":
		t.Category = "abuse"
	case "sexual", "abuse", "hate", "solicitation", "violence", "other":
	default:
		errs["category"] = "invalid"
	}
	if len(errs) > 0 {
		return BlockedTerm{}, validationError(errs)
	}
	out, err := r.AddTerm(ctx, t, p.UserID)
	if err == nil && s.deps.OnTermsChanged != nil {
		s.deps.OnTermsChanged()
	}
	return out, mapStrikeErr(err)
}

func (s *Service) SetTermEnabled(ctx context.Context, p auth.Principal, id string, enabled bool) (BlockedTerm, error) {
	r, err := s.strikes()
	if err != nil {
		return BlockedTerm{}, err
	}
	if !isUUID(id) {
		return BlockedTerm{}, apperr.NotFound("term")
	}
	out, err := r.SetTermEnabled(ctx, id, enabled, p.UserID)
	if err == nil && s.deps.OnTermsChanged != nil {
		s.deps.OnTermsChanged()
	}
	return out, mapStrikeErr(err)
}
