package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"dashuri/backend/internal/modules/moderation"
	"dashuri/backend/internal/modules/textfilter"
	"dashuri/backend/internal/platform/db"
)

// StrikesRepo implements moderation.StrikeRepository (moderation.events,
// moderation.user_strikes, moderation.policy, moderation.blocked_terms).
type StrikesRepo struct {
	Pool *pgxpool.Pool
	Tx   db.TxManager
}

var _ moderation.StrikeRepository = StrikesRepo{}

func policyStrikes(p moderation.StrikePolicy, source string) bool {
	switch source {
	case moderation.SourceChat, moderation.SourceInCallChat:
		return p.ChatStrikes
	case moderation.SourceArrivalPhoto:
		return p.PhotoStrikes
	case moderation.SourceVideoCall:
		return p.VideoStrikes
	}
	return false
}

func readPolicy(ctx context.Context, q Querier) (moderation.StrikePolicy, error) {
	var p moderation.StrikePolicy
	var at time.Time
	err := q.QueryRow(ctx, `select suspend_threshold, chat_strikes, photo_strikes, video_strikes, updated_at
		from moderation.policy where id`).Scan(&p.SuspendThreshold, &p.ChatStrikes, &p.PhotoStrikes, &p.VideoStrikes, &at)
	if errors.Is(err, pgx.ErrNoRows) {
		return moderation.StrikePolicy{SuspendThreshold: 5, ChatStrikes: true, PhotoStrikes: true, VideoStrikes: true}, nil
	}
	p.UpdatedAt = &at
	return p, err
}

// RecordIncident locks the user's strike row first, so two concurrent
// incidents for one user are serialized and each counts exactly once; the
// event insert is idempotent on dedupe_key.
func (r StrikesRepo) RecordIncident(ctx context.Context, in moderation.Incident, at time.Time) (moderation.IncidentOutcome, error) {
	var out moderation.IncidentOutcome
	err := r.Tx.WithTx(ctx, pgx.ReadCommitted, func(tx pgx.Tx) error {
		pol, err := readPolicy(ctx, tx)
		if err != nil {
			return err
		}
		out.Threshold = pol.SuspendThreshold
		if _, err := tx.Exec(ctx, `insert into moderation.user_strikes (user_id) values ($1) on conflict do nothing`, in.UserID); err != nil {
			return err
		}
		var active, total int
		var suspendedAt *time.Time
		if err := tx.QueryRow(ctx, `select active_strikes, total_events, suspended_at from moderation.user_strikes
			where user_id = $1 for update`, in.UserID).Scan(&active, &total, &suspendedAt); err != nil {
			return err
		}
		// Duplicate? Report the earlier event, change nothing.
		var existing string
		err = tx.QueryRow(ctx, `select id::text from moderation.events where dedupe_key = $1`, in.DedupeKey).Scan(&existing)
		if err == nil {
			out.EventID, out.ActiveStrikes = existing, active
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		strike := policyStrikes(pol, in.Source)
		newActive := active
		if strike {
			newActive++
		}
		var status string
		var roles []string
		if err := tx.QueryRow(ctx, `select status, roles from identity.accounts where id = $1 for update`, in.UserID).Scan(&status, &roles); err != nil {
			return err
		}
		isAdmin := false
		for _, r := range roles {
			if r == "admin" {
				isAdmin = true
			}
		}
		// Suspend at the threshold. Admin accounts are never auto-suspended
		// (it could lock the operator out); their incidents are recorded.
		suspend := strike && newActive >= pol.SuspendThreshold && statusRank[status] < statusRank["suspended"] && !isAdmin
		enforcement := in.Enforcement
		if enforcement == "" {
			enforcement = "none"
		}
		if suspend {
			enforcement = "suspended"
		}
		details := in.Details
		if details == nil {
			details = map[string]any{}
		}
		detailsJSON, err := json.Marshal(details)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `insert into moderation.events
			(user_id, source, category, related_type, related_id, dedupe_key, strike, provider, confidence, details, enforcement, created_at)
			values ($1, $2, $3, nullif($4, ''), nullif($5, ''), $6, $7, nullif($8, ''), $9, $10, $11, $12) returning id::text`,
			in.UserID, in.Source, in.Category, in.RelatedType, in.RelatedID, in.DedupeKey, strike, in.Provider,
			in.Confidence, detailsJSON, enforcement, at).Scan(&out.EventID); err != nil {
			return err
		}
		out.Recorded, out.Strike, out.ActiveStrikes = true, strike, newActive
		if _, err := tx.Exec(ctx, `update moderation.user_strikes set active_strikes = $2, total_events = $3,
			last_event_at = $4, updated_at = $4 where user_id = $1`, in.UserID, newActive, total+1, at); err != nil {
			return err
		}
		if suspend {
			reason := fmt.Sprintf("automatic: %d moderation strikes (threshold %d)", newActive, pol.SuspendThreshold)
			if _, err := tx.Exec(ctx, `update identity.accounts set status = 'suspended' where id = $1`, in.UserID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `insert into safety.enforcement_actions (user_id, action, reason, created_at)
				values ($1, 'suspend', $2, $3)`, in.UserID, reason, at); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `select set_config('dashuri.offline_reason', 'host_ineligible', true)`); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `update hosting.hosts set is_available = false where user_id = $1`, in.UserID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `update moderation.user_strikes set suspended_at = $2, suspension_event_id = $3
				where user_id = $1`, in.UserID, at, out.EventID); err != nil {
				return err
			}
			out.Suspended = true
			if err := callsAudit(ctx, tx, "system:moderation", "moderation.auto_suspended", in.UserID,
				map[string]any{"event_id": out.EventID, "active_strikes": newActive, "threshold": pol.SuspendThreshold}); err != nil {
				return err
			}
		}
		return callsAudit(ctx, tx, "system:moderation", "moderation.incident", in.UserID,
			map[string]any{"event_id": out.EventID, "source": in.Source, "category": in.Category, "strike": strike})
	})
	return out, err
}

func (r StrikesRepo) Policy(ctx context.Context) (moderation.StrikePolicy, error) {
	return readPolicy(ctx, r.Pool)
}

func (r StrikesRepo) UpdatePolicy(ctx context.Context, p moderation.StrikePolicy, by string, at time.Time) (moderation.StrikePolicy, error) {
	err := r.Tx.WithTx(ctx, pgx.ReadCommitted, func(tx pgx.Tx) error {
		before, err := readPolicy(ctx, tx)
		if err != nil {
			return err
		}
		// The row is created by the migration; the API role may only update it.
		tag, err := tx.Exec(ctx, `update moderation.policy set suspend_threshold = $1, chat_strikes = $2, photo_strikes = $3,
			video_strikes = $4, updated_at = $5, updated_by = $6 where id`,
			p.SuspendThreshold, p.ChatStrikes, p.PhotoStrikes, p.VideoStrikes, at, by)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return errors.New("moderation policy row missing (migration 20261204000100)")
		}
		return callsAudit(ctx, tx, by, "moderation.policy_updated", "moderation.policy", map[string]any{"before": before, "after": p})
	})
	if err != nil {
		return moderation.StrikePolicy{}, err
	}
	return readPolicy(ctx, r.Pool)
}

const eventCols = `e.id::text, e.user_id::text, p.display_name, e.source, e.category, e.related_type, e.related_id,
	e.strike, e.provider, e.confidence::float8, e.details, e.enforcement, e.created_at, e.reversed_at, e.reversed_by::text, e.reversal_reason`

func scanEvent(row pgx.Row) (moderation.ModerationEvent, error) {
	var e moderation.ModerationEvent
	var details []byte
	err := row.Scan(&e.ID, &e.UserID, &e.DisplayName, &e.Source, &e.Category, &e.RelatedType, &e.RelatedID,
		&e.Strike, &e.Provider, &e.Confidence, &details, &e.Enforcement, &e.CreatedAt, &e.ReversedAt, &e.ReversedBy, &e.ReversalReason)
	if err != nil {
		return e, err
	}
	e.Details = map[string]any{}
	_ = json.Unmarshal(details, &e.Details)
	return e, nil
}

func (r StrikesRepo) Events(ctx context.Context, f moderation.EventFilter) ([]moderation.ModerationEvent, error) {
	rows, err := r.Pool.Query(ctx, `select `+eventCols+`
		from moderation.events e left join identity.profiles p on p.user_id = e.user_id
		where ($1 = '' or e.user_id::text = $1) and ($2 = '' or e.source = $2) and ($3::timestamptz is null or e.created_at < $3)
		order by e.created_at desc limit $4`, f.UserID, f.Source, f.Before, f.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []moderation.ModerationEvent{}
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

const summarySelect = `select a.id::text, p.display_name, a.status, coalesce(s.active_strikes, 0), coalesce(s.total_events, 0),
	s.last_event_at, s.suspended_at,
	(select ea.reason from safety.enforcement_actions ea where ea.user_id = a.id and ea.action in ('suspend','ban')
	   order by ea.created_at desc limit 1)
	from identity.accounts a
	left join moderation.user_strikes s on s.user_id = a.id
	left join identity.profiles p on p.user_id = a.id`

func scanSummary(row pgx.Row) (moderation.StrikeSummary, error) {
	var s moderation.StrikeSummary
	err := row.Scan(&s.UserID, &s.DisplayName, &s.AccountStatus, &s.ActiveStrikes, &s.TotalEvents, &s.LastEventAt, &s.SuspendedAt, &s.SuspensionReason)
	if s.AccountStatus != "suspended" && s.AccountStatus != "banned" {
		s.SuspensionReason = nil
	}
	return s, err
}

func (r StrikesRepo) Summary(ctx context.Context, userID string) (moderation.StrikeSummary, error) {
	s, err := scanSummary(r.Pool.QueryRow(ctx, summarySelect+` where a.id = $1`, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return s, moderation.ErrEventNotFound
	}
	return s, err
}

func (r StrikesRepo) FlaggedUsers(ctx context.Context, suspendedOnly bool, limit int) ([]moderation.StrikeSummary, error) {
	where := ` where coalesce(s.total_events, 0) > 0`
	if suspendedOnly {
		where = ` where a.status in ('suspended','banned')`
	}
	rows, err := r.Pool.Query(ctx, summarySelect+where+` order by coalesce(s.active_strikes, 0) desc, s.last_event_at desc nulls last limit $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []moderation.StrikeSummary{}
	for rows.Next() {
		s, err := scanSummary(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r StrikesRepo) ReverseEvent(ctx context.Context, eventID, by, reason string, at time.Time) (moderation.ModerationEvent, error) {
	err := r.Tx.WithTx(ctx, pgx.ReadCommitted, func(tx pgx.Tx) error {
		var userID string
		var strike bool
		var reversed *time.Time
		err := tx.QueryRow(ctx, `select user_id::text, strike, reversed_at from moderation.events where id = $1`, eventID).Scan(&userID, &strike, &reversed)
		if errors.Is(err, pgx.ErrNoRows) {
			return moderation.ErrEventNotFound
		}
		if err != nil {
			return err
		}
		if userID == by {
			return moderation.ErrSelfDecision
		}
		// Same lock order as RecordIncident: strike row, then event.
		if _, err := tx.Exec(ctx, `insert into moderation.user_strikes (user_id) values ($1) on conflict do nothing`, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `select 1 from moderation.user_strikes where user_id = $1 for update`, userID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `update moderation.events set reversed_at = $2, reversed_by = $3, reversal_reason = $4
			where id = $1 and reversed_at is null`, eventID, at, by, reason)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return moderation.ErrAlreadyReversed
		}
		if strike {
			if _, err := tx.Exec(ctx, `update moderation.user_strikes set active_strikes = greatest(active_strikes - 1, 0), updated_at = $2
				where user_id = $1`, userID, at); err != nil {
				return err
			}
		}
		return callsAudit(ctx, tx, by, "moderation.event_reversed", eventID, map[string]any{"user_id": userID, "strike": strike, "reason": reason})
	})
	if err != nil {
		return moderation.ModerationEvent{}, err
	}
	return scanEvent(r.Pool.QueryRow(ctx, `select `+eventCols+` from moderation.events e
		left join identity.profiles p on p.user_id = e.user_id where e.id = $1`, eventID))
}

func (r StrikesRepo) Unsuspend(ctx context.Context, userID, by, reason string, at time.Time) (moderation.StrikeSummary, error) {
	err := r.Tx.WithTx(ctx, pgx.ReadCommitted, func(tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, `select status from identity.accounts where id = $1 for update`, userID).Scan(&status)
		if errors.Is(err, pgx.ErrNoRows) {
			return moderation.ErrEventNotFound
		}
		if err != nil {
			return err
		}
		if status != "suspended" {
			return moderation.ErrNotSuspended
		}
		if _, err := tx.Exec(ctx, `update identity.accounts set status = 'active' where id = $1`, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `update moderation.user_strikes set suspended_at = null, suspension_event_id = null, updated_at = $2
			where user_id = $1`, userID, at); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `insert into moderation.events (user_id, source, category, dedupe_key, strike, provider, details, enforcement, created_at)
			values ($1, 'admin', 'unsuspended', $2, false, 'staff', $3, 'none', $4)`,
			userID, "unsuspend:"+userID+":"+at.UTC().Format(time.RFC3339Nano), mustJSON(map[string]any{"by": by, "reason": reason}), at); err != nil {
			return err
		}
		return callsAudit(ctx, tx, by, "moderation.unsuspended", userID, map[string]any{"reason": reason})
	})
	if err != nil {
		return moderation.StrikeSummary{}, err
	}
	return r.Summary(ctx, userID)
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func (r StrikesRepo) Terms(ctx context.Context) ([]moderation.BlockedTerm, error) {
	rows, err := r.Pool.Query(ctx, `select id::text, term, match, category, enabled, created_at from moderation.blocked_terms order by category, term`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []moderation.BlockedTerm{}
	for rows.Next() {
		var t moderation.BlockedTerm
		if err := rows.Scan(&t.ID, &t.Term, &t.Match, &t.Category, &t.Enabled, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (r StrikesRepo) AddTerm(ctx context.Context, t moderation.BlockedTerm, by string) (moderation.BlockedTerm, error) {
	err := r.Tx.WithTx(ctx, pgx.ReadCommitted, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `insert into moderation.blocked_terms (term, match, category, created_by) values ($1, $2, $3, $4)
			returning id::text, term, match, category, enabled, created_at`, t.Term, t.Match, t.Category, by).
			Scan(&t.ID, &t.Term, &t.Match, &t.Category, &t.Enabled, &t.CreatedAt)
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23505" {
			return moderation.ErrTermExists
		}
		if err != nil {
			return err
		}
		// The term itself is not written to the audit log (it is in the table).
		return callsAudit(ctx, tx, by, "moderation.term_added", t.ID, map[string]any{"match": t.Match, "category": t.Category})
	})
	return t, err
}

func (r StrikesRepo) SetTermEnabled(ctx context.Context, id string, enabled bool, by string) (moderation.BlockedTerm, error) {
	var t moderation.BlockedTerm
	err := r.Tx.WithTx(ctx, pgx.ReadCommitted, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `update moderation.blocked_terms set enabled = $2 where id = $1
			returning id::text, term, match, category, enabled, created_at`, id, enabled).
			Scan(&t.ID, &t.Term, &t.Match, &t.Category, &t.Enabled, &t.CreatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return moderation.ErrEventNotFound
		}
		if err != nil {
			return err
		}
		return callsAudit(ctx, tx, by, "moderation.term_enabled", id, map[string]any{"enabled": enabled})
	})
	return t, err
}

// EnabledTerms loads the dictionary for the chat matcher.
func (r StrikesRepo) EnabledTerms(ctx context.Context) ([]textfilter.Term, error) {
	rows, err := r.Pool.Query(ctx, `select term, match, category from moderation.blocked_terms where enabled`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []textfilter.Term
	for rows.Next() {
		var t textfilter.Term
		if err := rows.Scan(&t.Text, &t.Match, &t.Category); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
