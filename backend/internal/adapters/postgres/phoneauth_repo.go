package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PhoneUserLookup reads the Supabase Auth user id for a phone number through
// identity.auth_user_id_by_phone (migration 20261201000100).
type PhoneUserLookup struct{ Pool *pgxpool.Pool }

// AuthUserIDByPhone returns "" when no user has the phone.
func (l PhoneUserLookup) AuthUserIDByPhone(ctx context.Context, phoneDigits string) (string, error) {
	var id pgtype.UUID
	if err := l.Pool.QueryRow(ctx, `select identity.auth_user_id_by_phone($1)`, phoneDigits).Scan(&id); err != nil {
		return "", err
	}
	if !id.Valid {
		return "", nil
	}
	return id.String(), nil
}

// SMSAllowance counts sign-in SMS per phone per day through
// identity.take_sms_allowance (migration 20261201000200).
type SMSAllowance struct{ Pool *pgxpool.Pool }

// Take records one SMS; ok=false when today's limit is already reached.
func (a SMSAllowance) Take(ctx context.Context, phoneHash string, day time.Time, limit int) (int, bool, error) {
	var left pgtype.Int4
	err := a.Pool.QueryRow(ctx, `select identity.take_sms_allowance($1, $2::date, $3)`,
		phoneHash, day.Format("2006-01-02"), limit).Scan(&left)
	if err != nil {
		return 0, false, err
	}
	if !left.Valid {
		return 0, false, nil
	}
	return int(left.Int32), true, nil
}

// Peek returns how many SMS are left today without recording one
// (identity.peek_sms_allowance, migration 20261207000200).
func (a SMSAllowance) Peek(ctx context.Context, phoneHash string, day time.Time, limit int) (int, error) {
	var left int
	err := a.Pool.QueryRow(ctx, `select identity.peek_sms_allowance($1, $2::date, $3)`,
		phoneHash, day.Format("2006-01-02"), limit).Scan(&left)
	return left, err
}
