package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"dashuri/backend/internal/modules/staff"
)

// StaffRepo stores Dashuri Admin members, sessions and events (schema staff).
type StaffRepo struct{ Pool *pgxpool.Pool }

var _ staff.Repo = StaffRepo{}

var uuidRE = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

const staffMemberCols = `id::text, email, name, role, status, coalesce(password_hash, ''), totp_secret, totp_pending,
	totp_last_step, setup_expires_at, failed_attempts, locked_until, last_sign_in_at, created_at`

func scanStaffMember(row pgx.Row) (staff.Member, error) {
	var m staff.Member
	err := row.Scan(&m.ID, &m.Email, &m.Name, &m.Role, &m.Status, &m.PasswordHash, &m.TOTPSecret, &m.TOTPPending,
		&m.TOTPLastStep, &m.SetupExpiresAt, &m.FailedAttempts, &m.LockedUntil, &m.LastSignInAt, &m.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return m, staff.ErrNotFound
	}
	return m, err
}

func (r StaffRepo) MemberByEmail(ctx context.Context, email string) (staff.Member, error) {
	return scanStaffMember(r.Pool.QueryRow(ctx,
		`select `+staffMemberCols+` from staff.members where email = $1 and status <> 'removed'`, email))
}

func (r StaffRepo) MemberByID(ctx context.Context, id string) (staff.Member, error) {
	if !uuidRE.MatchString(id) {
		return staff.Member{}, staff.ErrNotFound
	}
	return scanStaffMember(r.Pool.QueryRow(ctx, `select `+staffMemberCols+` from staff.members where id = $1`, id))
}

func (r StaffRepo) MemberBySetupToken(ctx context.Context, hash string) (staff.Member, error) {
	return scanStaffMember(r.Pool.QueryRow(ctx,
		`select `+staffMemberCols+` from staff.members where setup_token_hash = $1`, hash))
}

func (r StaffRepo) Members(ctx context.Context) ([]staff.Member, error) {
	rows, err := r.Pool.Query(ctx, `select `+staffMemberCols+` from staff.members
		where status <> 'removed' order by (role = 'owner') desc, created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []staff.Member
	for rows.Next() {
		m, err := scanStaffMember(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r StaffRepo) CreateMember(ctx context.Context, email, name, role, setupHash string, setupExpires time.Time, invitedBy string) (string, error) {
	var by *string
	if invitedBy != "" {
		by = &invitedBy
	}
	var id string
	err := r.Pool.QueryRow(ctx, `select staff.create_member($1, $2, $3, $4, $5, $6)::text`,
		email, name, role, setupHash, setupExpires, by).Scan(&id)
	return id, err
}

func (r StaffRepo) RecordFailure(ctx context.Context, id string, lockUntil time.Time, maxFailures int) error {
	_, err := r.Pool.Exec(ctx, `update staff.members
		set failed_attempts = failed_attempts + 1,
		    locked_until = case when failed_attempts + 1 >= $3 then $2 else locked_until end
		where id = $1`, id, lockUntil, maxFailures)
	return err
}

func (r StaffRepo) RecordSignIn(ctx context.Context, id string, step int64) error {
	_, err := r.Pool.Exec(ctx, `update staff.members
		set failed_attempts = 0, locked_until = null, totp_last_step = greatest(totp_last_step, $2),
		    last_sign_in_at = now()
		where id = $1`, id, step)
	return err
}

func (r StaffRepo) SetPendingTOTP(ctx context.Context, id string, sealed []byte) error {
	_, err := r.Pool.Exec(ctx, `update staff.members set totp_pending = $2 where id = $1`, id, sealed)
	return err
}

func (r StaffRepo) CompleteSetup(ctx context.Context, id, passwordHash string, sealed []byte, step int64) error {
	_, err := r.Pool.Exec(ctx, `update staff.members
		set password_hash = $2, totp_secret = $3, totp_pending = null, totp_last_step = $4,
		    status = 'active', setup_token_hash = null, setup_expires_at = null,
		    failed_attempts = 0, locked_until = null, last_sign_in_at = now()
		where id = $1 and status = 'invited'`, id, passwordHash, sealed, step)
	return err
}

func (r StaffRepo) SetStatus(ctx context.Context, id, status string) error {
	_, err := r.Pool.Exec(ctx, `update staff.members
		set status = $2,
		    setup_token_hash = case when $2 = 'removed' then null else setup_token_hash end
		where id = $1`, id, status)
	return err
}

func (r StaffRepo) ResetMember(ctx context.Context, id, setupHash string, setupExpires time.Time) error {
	_, err := r.Pool.Exec(ctx, `update staff.members
		set status = 'invited', password_hash = null, totp_secret = null, totp_pending = null,
		    setup_token_hash = $2, setup_expires_at = $3, failed_attempts = 0, locked_until = null
		where id = $1`, id, setupHash, setupExpires)
	return err
}

func (r StaffRepo) CreateSession(ctx context.Context, s staff.Session) error {
	_, err := r.Pool.Exec(ctx, `insert into staff.sessions (member_id, kind, token_hash, user_agent, expires_at)
		values ($1, $2, $3, nullif($4, ''), $5)`, s.MemberID, s.Kind, s.TokenHash, s.UserAgent, s.ExpiresAt)
	return err
}

func (r StaffRepo) SessionByToken(ctx context.Context, hash, kind string, now time.Time) (staff.Session, error) {
	var s staff.Session
	err := r.Pool.QueryRow(ctx, `select id::text, member_id::text, kind, token_hash, attempts, coalesce(user_agent, ''),
			expires_at, last_seen_at
		from staff.sessions
		where token_hash = $1 and kind = $2 and revoked_at is null and expires_at > $3`, hash, kind, now).
		Scan(&s.ID, &s.MemberID, &s.Kind, &s.TokenHash, &s.Attempts, &s.UserAgent, &s.ExpiresAt, &s.LastSeenAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, staff.ErrNotFound
	}
	return s, err
}

func (r StaffRepo) BumpAttempts(ctx context.Context, sessionID string) error {
	_, err := r.Pool.Exec(ctx, `update staff.sessions set attempts = attempts + 1 where id = $1`, sessionID)
	return err
}

func (r StaffRepo) TouchSession(ctx context.Context, id string, now time.Time) error {
	_, err := r.Pool.Exec(ctx, `update staff.sessions set last_seen_at = $2 where id = $1`, id, now)
	return err
}

func (r StaffRepo) RevokeSession(ctx context.Context, id string) error {
	_, err := r.Pool.Exec(ctx, `update staff.sessions set revoked_at = now() where id = $1 and revoked_at is null`, id)
	return err
}

func (r StaffRepo) RevokeAll(ctx context.Context, memberID string) error {
	_, err := r.Pool.Exec(ctx, `update staff.sessions set revoked_at = now()
		where member_id = $1 and revoked_at is null`, memberID)
	return err
}

func (r StaffRepo) AddEvent(ctx context.Context, e staff.Event) error {
	detail := e.Detail
	if detail == nil {
		detail = map[string]any{}
	}
	b, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	_, err = r.Pool.Exec(ctx, `insert into staff.events (member_id, actor_id, action, detail, ip)
		values (nullif($1, '')::uuid, nullif($2, '')::uuid, $3, $4, nullif($5, ''))`,
		e.MemberID, e.ActorID, e.Action, b, e.IP)
	return err
}
