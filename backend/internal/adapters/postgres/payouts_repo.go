package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"dashuri/backend/internal/modules/ledger"
	"dashuri/backend/internal/modules/payouts"
	"dashuri/backend/internal/platform/db"
)

// PayoutsRepo implements payouts.Repository.
type PayoutsRepo struct {
	Pool *pgxpool.Pool
	Tx   db.TxManager
}

var _ payouts.Repository = PayoutsRepo{}

func (r PayoutsRepo) fin() FinanceStore { return FinanceStore{Pool: r.Pool} }

func (r PayoutsRepo) BeginWebhook(ctx context.Context, provider, eventID, eventType, entityID string, payload []byte) (bool, error) {
	return r.fin().BeginWebhook(ctx, provider, eventID, eventType, entityID, payload)
}
func (r PayoutsRepo) FinishWebhook(ctx context.Context, provider, eventID, outcome, errText string) error {
	return r.fin().FinishWebhook(ctx, provider, eventID, outcome, errText)
}
func (r PayoutsRepo) StartReconRun(ctx context.Context, kind string, from, to time.Time) (string, error) {
	return r.fin().StartReconRun(ctx, kind, from, to)
}
func (r PayoutsRepo) AddReconItem(ctx context.Context, runID, kind, provider, ref string, d map[string]any) (bool, error) {
	return r.fin().AddReconItem(ctx, runID, kind, provider, ref, d)
}
func (r PayoutsRepo) FinishReconRun(ctx context.Context, runID, status string, checked, n int, sum map[string]any, errText string) error {
	return r.fin().FinishReconRun(ctx, runID, status, checked, n, sum, errText)
}
func (r PayoutsRepo) Audit(ctx context.Context, actor, action, target string, details map[string]any) error {
	return InsertAudit(ctx, r.Pool, actor, action, target, details)
}

// openStatuses hold Beans in bean_payout_pending.
const openStatuses = `('requested','approved','processing','attention','in_cycle')`

func (r PayoutsRepo) Eligibility(ctx context.Context, hostID string) (payouts.Eligibility, error) {
	var e payouts.Eligibility
	var fa *string
	err := r.Pool.QueryRow(ctx, `
		select coalesce(h.state = 'approved', false), coalesce(h.verification_status = 'verified', false),
		       coalesce(b.name_verified and b.status = 'active' and b.fund_account_id is not null
		                and b.validation_status = 'completed' and b.validation_account_status = 'active', false),
		       b.fund_account_id, coalesce(a.status = 'active', false)
		  from (select 1) one
		  left join hosting.hosts h on h.user_id = $1
		  left join payouts.beneficiaries b on b.host_id = $1
		  left join identity.accounts a on a.id = $1`, hostID).
		Scan(&e.HostApproved, &e.Verified, &e.PayoutVerified, &fa, &e.AccountActive)
	if fa != nil {
		e.FundAccountID = *fa
	}
	return e, err
}

func (r PayoutsRepo) HasOpenWithdrawal(ctx context.Context, hostID string) (bool, error) {
	var ok bool
	err := r.Pool.QueryRow(ctx, `select exists (select 1 from payouts.withdrawals where host_id = $1 and status in `+openStatuses+`)`, hostID).Scan(&ok)
	return ok, err
}

func (r PayoutsRepo) RequestWithdrawal(ctx context.Context, hostID string, beans, paise, feePaise int64, fundAccountID string, entry func(string) ledger.Entry) (payouts.Withdrawal, error) {
	var w payouts.Withdrawal
	err := r.Tx.WithTx(ctx, pgx.ReadCommitted, func(tx pgx.Tx) error {
		// The balance lock serialises this host's concurrent requests, so the
		// open-withdrawal check below sees any request committed before it.
		bal, err := LockUserBalances(ctx, tx, hostID, ledger.UserBeanAvailable)
		if err != nil {
			return err
		}
		var open bool
		if err := tx.QueryRow(ctx, `select exists (select 1 from payouts.withdrawals where host_id = $1 and status in `+openStatuses+`)`, hostID).Scan(&open); err != nil {
			return err
		}
		if open {
			return payouts.ErrOpenWithdrawal
		}
		if bal[ledger.UserBeanAvailable] < beans {
			return payouts.ErrInsufficient
		}
		var id string
		if err := tx.QueryRow(ctx, `select gen_random_uuid()::text`).Scan(&id); err != nil {
			return err
		}
		entryID, _, err := PostEntry(ctx, tx, entry(id))
		if errors.Is(err, ErrInsufficientBalance) {
			return payouts.ErrInsufficient
		}
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			insert into payouts.withdrawals (id, host_id, beans, amount_paise, fee_paise, status, request_entry_id, fund_account_id)
			values ($1, $2, $3, $4, $7, 'requested', $5, $6)
			returning id::text, beans, amount_paise, fee_paise, status, requested_at, paid_at`, id, hostID, beans, paise, entryID, nullIfEmpty(fundAccountID), feePaise).
			Scan(&w.Id, &w.Beans, &w.AmountPaise, &w.FeePaise, &w.Status, &w.RequestedAt, &w.PaidAt); err != nil {
			if IsUniqueViolation(err, "withdrawals_one_open_per_host") {
				return payouts.ErrOpenWithdrawal
			}
			return err
		}
		w.NetPaise = w.AmountPaise - w.FeePaise
		return InsertAudit(ctx, tx, hostID, "payouts.withdrawal_requested", id, map[string]any{"beans": beans, "amount_paise": paise, "fee_paise": feePaise})
	})
	return w, err
}

func (r PayoutsRepo) ListWithdrawals(ctx context.Context, hostID, cursor string, limit int) ([]payouts.Withdrawal, string, error) {
	cur, err := DecodeCursor(cursor)
	if err != nil || (cur != nil && !isUUIDString(cur.ID)) {
		return nil, "", payouts.ErrBadCursor
	}
	args := []any{hostID, limit + 1}
	cond := ""
	if cur != nil {
		cond = `and (requested_at, id) < ($3, $4::uuid)`
		args = append(args, cur.At, cur.ID)
	}
	rows, err := r.Pool.Query(ctx, `
		select id::text, beans, amount_paise, fee_paise, status, requested_at, paid_at from payouts.withdrawals
		 where host_id = $1 `+cond+` order by requested_at desc, id desc limit $2`, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var out []payouts.Withdrawal
	for rows.Next() {
		var w payouts.Withdrawal
		if err := rows.Scan(&w.Id, &w.Beans, &w.AmountPaise, &w.FeePaise, &w.Status, &w.RequestedAt, &w.PaidAt); err != nil {
			return nil, "", err
		}
		w.NetPaise = w.AmountPaise - w.FeePaise
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		last := out[len(out)-1]
		next = EncodeCursor(last.RequestedAt, last.Id)
	}
	return out, next, nil
}

const withdrawalCols = `id::text, host_id::text, beans, amount_paise, tds_paise, fee_paise, status, coalesce(fund_account_id, ''), requested_at`

func scanWithdrawal(row pgx.Row) (payouts.WithdrawalRecord, error) {
	var w payouts.WithdrawalRecord
	err := row.Scan(&w.ID, &w.HostID, &w.Beans, &w.AmountPaise, &w.TDSPaise, &w.FeePaise, &w.Status, &w.FundAccountID, &w.RequestedAt)
	return w, err
}

func (r PayoutsRepo) Withdrawal(ctx context.Context, id string) (payouts.WithdrawalRecord, bool, error) {
	if !isUUIDString(id) {
		return payouts.WithdrawalRecord{}, false, nil
	}
	w, err := scanWithdrawal(r.Pool.QueryRow(ctx, `select `+withdrawalCols+` from payouts.withdrawals where id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return w, false, nil
	}
	return w, err == nil, err
}

// ---------------------------------------------------------------- beneficiaries

const beneficiaryCols = `host_id::text, provider, coalesce(method, ''), coalesce(contact_id, ''), coalesce(fund_account_id, ''),
	coalesce(holder_name, ''), coalesce(account_last4, ''), coalesce(ifsc, ''), coalesce(vpa_masked, ''), coalesce(validation_id, ''),
	validation_status, coalesce(validation_account_status, ''), coalesce(registered_name, ''), name_review, name_verified, status, updated_at`

func scanBeneficiary(row pgx.Row) (payouts.BeneficiaryRecord, error) {
	var b payouts.BeneficiaryRecord
	err := row.Scan(&b.HostID, &b.Provider, &b.Method, &b.ContactID, &b.FundAccountID, &b.HolderName, &b.AccountLast4, &b.IFSC,
		&b.VPAMasked, &b.ValidationID, &b.ValidationStatus, &b.ValidationAccountStatus, &b.RegisteredName, &b.NameReview,
		&b.NameVerified, &b.Status, &b.UpdatedAt)
	return b, err
}

func (r PayoutsRepo) Beneficiary(ctx context.Context, hostID string) (payouts.BeneficiaryRecord, bool, error) {
	b, err := scanBeneficiary(r.Pool.QueryRow(ctx, `select `+beneficiaryCols+` from payouts.beneficiaries where host_id = $1`, hostID))
	if errors.Is(err, pgx.ErrNoRows) {
		return b, false, nil
	}
	return b, err == nil, err
}

func (r PayoutsRepo) SaveBeneficiary(ctx context.Context, b payouts.BeneficiaryRecord, actor string) error {
	return r.Tx.WithTx(ctx, pgx.ReadCommitted, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			insert into payouts.beneficiaries (host_id, provider, beneficiary_ref, name_verified, method, contact_id, fund_account_id,
			    holder_name, account_last4, ifsc, vpa_masked, validation_id, validation_status, validation_account_status,
			    registered_name, name_review, reviewed_by, reviewed_at, status)
			values ($1, $2, $3, false, $4, $5, $3, $6, $7, $8, $9, $10, $11, $12, $13, 'pending', null, null, 'active')
			on conflict (host_id) do update set provider = excluded.provider, beneficiary_ref = excluded.beneficiary_ref,
			    name_verified = false, method = excluded.method, contact_id = excluded.contact_id, fund_account_id = excluded.fund_account_id,
			    holder_name = excluded.holder_name, account_last4 = excluded.account_last4, ifsc = excluded.ifsc,
			    vpa_masked = excluded.vpa_masked, validation_id = excluded.validation_id, validation_status = excluded.validation_status,
			    validation_account_status = excluded.validation_account_status, registered_name = excluded.registered_name,
			    name_review = 'pending', reviewed_by = null, reviewed_at = null, status = 'active'`,
			b.HostID, b.Provider, b.FundAccountID, b.Method, b.ContactID, b.HolderName, nullIfEmpty(b.AccountLast4), nullIfEmpty(b.IFSC),
			nullIfEmpty(b.VPAMasked), nullIfEmpty(b.ValidationID), b.ValidationStatus, nullIfEmpty(b.ValidationAccountStatus),
			nullIfEmpty(b.RegisteredName))
		if IsUniqueViolation(err, "beneficiaries_fund_account_id") {
			return payouts.ErrDestinationInUse
		}
		if err != nil {
			return err
		}
		return InsertAudit(ctx, tx, actor, "payouts.method_set", b.HostID, map[string]any{
			"method": b.Method, "account_last4": b.AccountLast4, "vpa": b.VPAMasked, "validation_status": b.ValidationStatus})
	})
}

func (r PayoutsRepo) ApplyValidation(ctx context.Context, v payouts.Validation) (string, bool, error) {
	status := "pending"
	switch v.Status {
	case payouts.ValidationCompleted:
		status = "completed"
	case payouts.ValidationFailed:
		status = "failed"
	}
	var host string
	err := r.Pool.QueryRow(ctx, `
		update payouts.beneficiaries set validation_status = $2, validation_account_status = nullif($3, ''),
		       registered_name = coalesce(nullif($4, ''), registered_name),
		       name_verified = name_verified and $2 = 'completed' and $3 = 'active'
		 where validation_id = $1
		returning host_id::text`, v.ID, status, v.AccountStatus, v.RegisteredName).Scan(&host)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return host, true, InsertAudit(ctx, r.Pool, "provider:razorpayx", "payouts.method_validated", host, map[string]any{
		"validation_status": status, "account_status": v.AccountStatus})
}

func (r PayoutsRepo) PendingValidations(ctx context.Context, limit int) ([]payouts.BeneficiaryRecord, error) {
	rows, err := r.Pool.Query(ctx, `select `+beneficiaryCols+` from payouts.beneficiaries
		where status = 'active' and fund_account_id is not null and validation_status in ('pending','not_started')
		order by updated_at limit $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []payouts.BeneficiaryRecord
	for rows.Next() {
		b, err := scanBeneficiary(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (r PayoutsRepo) ReviewBeneficiary(ctx context.Context, hostID, staffID string, approve bool, note string) (payouts.BeneficiaryRecord, error) {
	var out payouts.BeneficiaryRecord
	err := r.Tx.WithTx(ctx, pgx.ReadCommitted, func(tx pgx.Tx) error {
		b, err := scanBeneficiary(tx.QueryRow(ctx, `select `+beneficiaryCols+` from payouts.beneficiaries where host_id = $1 for update`, hostID))
		if errors.Is(err, pgx.ErrNoRows) {
			return payouts.ErrNotFound
		}
		if err != nil {
			return err
		}
		if approve && (b.ValidationStatus != "completed" || b.ValidationAccountStatus != "active" || b.Status != "active") {
			return payouts.ErrBeneficiaryState
		}
		decision := "rejected"
		if approve {
			decision = "approved"
		}
		if _, err := tx.Exec(ctx, `update payouts.beneficiaries set name_review = $2, name_verified = $3, reviewed_by = $4, reviewed_at = now()
			where host_id = $1`, hostID, decision, approve, staffID); err != nil {
			return err
		}
		b.NameReview, b.NameVerified = decision, approve
		out = b
		return InsertAudit(ctx, tx, staffID, "payouts.method_"+decision, hostID, map[string]any{"note": note, "fund_account_id": b.FundAccountID})
	})
	return out, err
}

func (r PayoutsRepo) CountMethodChangesSince(ctx context.Context, hostID string, since time.Time) (int, error) {
	var n int
	err := r.Pool.QueryRow(ctx, `select count(*) from audit.events where action = 'payouts.method_set' and target = $1 and at >= $2`,
		hostID, since).Scan(&n)
	return n, err
}

// ---------------------------------------------------------------- attempts

const attemptCols = `a.id::text, a.withdrawal_id::text, w.host_id::text, a.provider, a.idempotency_key, coalesce(a.provider_payout_id, ''),
	a.status, a.mode, a.amount_paise, coalesce(w.fund_account_id, ''), a.created_at`

const attemptFrom = ` from payouts.payout_attempts a join payouts.withdrawals w on w.id = a.withdrawal_id `

func scanAttempt(row pgx.Row) (payouts.AttemptRecord, error) {
	var a payouts.AttemptRecord
	err := row.Scan(&a.ID, &a.WithdrawalID, &a.HostID, &a.Provider, &a.IdempotencyKey, &a.ProviderPayoutID, &a.Status, &a.Mode,
		&a.AmountPaise, &a.FundAccountID, &a.CreatedAt)
	return a, err
}

func (r PayoutsRepo) oneAttempt(ctx context.Context, q Querier, where string, arg any) (payouts.AttemptRecord, bool, error) {
	a, err := scanAttempt(q.QueryRow(ctx, `select `+attemptCols+attemptFrom+where, arg))
	if errors.Is(err, pgx.ErrNoRows) {
		return a, false, nil
	}
	return a, err == nil, err
}

func (r PayoutsRepo) Attempt(ctx context.Context, id string) (payouts.AttemptRecord, bool, error) {
	if !isUUIDString(id) {
		return payouts.AttemptRecord{}, false, nil
	}
	return r.oneAttempt(ctx, r.Pool, `where a.id = $1`, id)
}

func (r PayoutsRepo) AttemptByProviderID(ctx context.Context, id string) (payouts.AttemptRecord, bool, error) {
	return r.oneAttempt(ctx, r.Pool, `where a.provider_payout_id = $1`, id)
}

func (r PayoutsRepo) LiveAttempt(ctx context.Context, withdrawalID string) (payouts.AttemptRecord, bool, error) {
	if !isUUIDString(withdrawalID) {
		return payouts.AttemptRecord{}, false, nil
	}
	return r.oneAttempt(ctx, r.Pool, `where a.withdrawal_id = $1 and a.status in ('creating','queued','pending','processing')
		order by a.created_at desc limit 1`, withdrawalID)
}

func (r PayoutsRepo) attemptList(ctx context.Context, where string, args ...any) ([]payouts.AttemptRecord, error) {
	rows, err := r.Pool.Query(ctx, `select `+attemptCols+attemptFrom+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []payouts.AttemptRecord
	for rows.Next() {
		a, err := scanAttempt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (r PayoutsRepo) OpenAttempts(ctx context.Context, limit int) ([]payouts.AttemptRecord, error) {
	return r.attemptList(ctx, `where a.status in ('creating','queued','pending','processing') order by a.created_at limit $1`, limit)
}

func (r PayoutsRepo) UTRInUse(ctx context.Context, utr, exceptAttemptID string) (bool, error) {
	var used bool
	err := r.Pool.QueryRow(ctx, `select exists (select 1 from payouts.payout_attempts
		where upper(utr) = upper($1) and id::text <> $2)`, utr, exceptAttemptID).Scan(&used)
	return used, err
}

func (r PayoutsRepo) AttemptsUpdatedBetween(ctx context.Context, from, to time.Time, limit int) ([]payouts.AttemptRecord, error) {
	return r.attemptList(ctx, `where a.updated_at >= $1 and a.updated_at < $2 order by a.updated_at limit $3`, from, to, limit)
}

func lockWithdrawal(ctx context.Context, tx pgx.Tx, id string) (payouts.WithdrawalRecord, error) {
	w, err := scanWithdrawal(tx.QueryRow(ctx, `select `+withdrawalCols+` from payouts.withdrawals where id = $1 for update`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return w, payouts.ErrNotFound
	}
	return w, err
}

func statusIn(s string, set []string) bool {
	for _, x := range set {
		if x == s {
			return true
		}
	}
	return false
}

func (r PayoutsRepo) StartAttempt(ctx context.Context, withdrawalID string, from []string, staffID, note, mode, fundAccountID, provider string) (payouts.AttemptRecord, error) {
	var out payouts.AttemptRecord
	if !isUUIDString(withdrawalID) {
		return out, payouts.ErrNotFound
	}
	err := r.Tx.WithTx(ctx, pgx.ReadCommitted, func(tx pgx.Tx) error {
		w, err := lockWithdrawal(ctx, tx, withdrawalID)
		if err != nil {
			return err
		}
		if !statusIn(w.Status, from) {
			return payouts.ErrWithdrawalState
		}
		var live bool
		if err := tx.QueryRow(ctx, `select exists (select 1 from payouts.payout_attempts where withdrawal_id = $1
			and status in ('creating','queued','pending','processing','processed'))`, withdrawalID).Scan(&live); err != nil {
			return err
		}
		if live {
			return payouts.ErrWithdrawalState
		}
		amount := w.AmountPaise - w.TDSPaise - w.FeePaise
		var id string
		if err := tx.QueryRow(ctx, `select gen_random_uuid()::text`).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			insert into payouts.payout_attempts (id, withdrawal_id, provider, idempotency_key, status, mode, amount_paise, initiated_by)
			values ($1, $2, $3, $4, 'creating', $5, $6, $7)`, id, withdrawalID, provider, "dsh-"+id, mode, amount, staffID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			update payouts.withdrawals set status = 'processing', fund_account_id = $2,
			       reviewed_by = coalesce(reviewed_by, $3), reviewed_at = coalesce(reviewed_at, now()),
			       review_note = coalesce(nullif($4, ''), review_note)
			 where id = $1`, withdrawalID, fundAccountID, staffID, note); err != nil {
			return err
		}
		action := "payouts.withdrawal_approved"
		if w.Status != payouts.WRequested {
			action = "payouts.payout_retried"
		}
		out = payouts.AttemptRecord{ID: id, WithdrawalID: withdrawalID, HostID: w.HostID, Provider: provider, IdempotencyKey: "dsh-" + id,
			Status: payouts.AttemptCreating, Mode: mode, AmountPaise: amount, FundAccountID: fundAccountID, CreatedAt: time.Now()}
		return InsertAudit(ctx, tx, staffID, action, withdrawalID, map[string]any{
			"attempt_id": id, "amount_paise": amount, "mode": mode, "note": note, "fund_account_id": fundAccountID})
	})
	return out, err
}

func (r PayoutsRepo) Release(ctx context.Context, withdrawalID string, from []string, to, actor, note string, at time.Time) (payouts.WithdrawalRecord, error) {
	var out payouts.WithdrawalRecord
	if !isUUIDString(withdrawalID) {
		return out, payouts.ErrNotFound
	}
	err := r.Tx.WithTx(ctx, pgx.ReadCommitted, func(tx pgx.Tx) error {
		w, err := lockWithdrawal(ctx, tx, withdrawalID)
		if err != nil {
			return err
		}
		if !statusIn(w.Status, from) {
			return payouts.ErrWithdrawalState
		}
		var live bool
		if err := tx.QueryRow(ctx, `select exists (select 1 from payouts.payout_attempts where withdrawal_id = $1
			and status in ('creating','queued','pending','processing','processed'))`, withdrawalID).Scan(&live); err != nil {
			return err
		}
		if live {
			return payouts.ErrWithdrawalState
		}
		entryID, _, err := PostEntry(ctx, tx, ledger.WithdrawalReleased(w.HostID, w.ID, w.Beans, at))
		if err != nil {
			return err
		}
		// A host cancelling is not a review; staff decisions record the reviewer.
		var reviewer *string
		if isUUIDString(actor) && actor != w.HostID {
			reviewer = &actor
		}
		if _, err := tx.Exec(ctx, `
			update payouts.withdrawals set status = $2, release_entry_id = $3, review_note = coalesce(nullif($4, ''), review_note),
			       reviewed_by = coalesce($5::uuid, reviewed_by), reviewed_at = case when $5::uuid is null then reviewed_at else now() end
			 where id = $1`, w.ID, to, entryID, note, reviewer); err != nil {
			return err
		}
		w.Status = to
		out = w
		return InsertAudit(ctx, tx, actor, "payouts.withdrawal_"+to, w.ID, map[string]any{"beans_released": w.Beans, "note": note})
	})
	return out, err
}

// attemptRank orders statuses so a late or replayed snapshot never moves an
// attempt backwards. Final failures (and reversal) are terminal.
func attemptRank(s string) int {
	switch s {
	case payouts.AttemptCreating:
		return 0
	case payouts.PayoutQueued, payouts.PayoutPending:
		return 1
	case payouts.PayoutProcessing:
		return 2
	case payouts.PayoutProcessed:
		return 3
	case payouts.PayoutReversed, payouts.PayoutFailed, payouts.PayoutRejected, payouts.PayoutCancelled:
		return 4
	}
	return -1
}

func (r PayoutsRepo) ApplyAttempt(ctx context.Context, attemptID string, pp payouts.ProviderPayout, actor string, at time.Time) (payouts.AttemptTransition, error) {
	var tr payouts.AttemptTransition
	err := r.Tx.WithTx(ctx, pgx.ReadCommitted, func(tx pgx.Tx) error {
		tr = payouts.AttemptTransition{}
		a, ok, err := r.oneAttempt(ctx, tx, `where a.id = $1 for update of a`, attemptID)
		if err != nil {
			return err
		}
		if !ok {
			return payouts.ErrNotFound
		}
		w, err := lockWithdrawal(ctx, tx, a.WithdrawalID)
		if err != nil {
			return err
		}
		tr.Attempt, tr.From, tr.To, tr.WithdrawalStatus = a, a.Status, a.Status, w.Status
		newRank, curRank := attemptRank(pp.Status), attemptRank(a.Status)
		if newRank < 0 {
			return nil // unknown provider status: ignore, the poll job will see the next one
		}
		// Always keep provider facts (id, UTR, fees) even on a stale snapshot.
		if _, err := tx.Exec(ctx, `
			update payouts.payout_attempts set provider_payout_id = coalesce(provider_payout_id, nullif($2, '')),
			       utr = coalesce(nullif($3, ''), utr), fees_paise = coalesce($4, fees_paise), tax_paise = coalesce($5, tax_paise)
			 where id = $1`, a.ID, pp.ID, pp.UTR, pp.FeesPaise, pp.TaxPaise); err != nil {
			return err
		}
		if curRank == 4 || newRank < curRank || pp.Status == a.Status {
			return nil
		}
		// A processed payout can only become reversed, never failed.
		if curRank == 3 && pp.Status != payouts.PayoutReversed {
			return nil
		}
		set := func(status string, extra string, args ...any) error {
			q := `update payouts.payout_attempts set status = $2, failure_reason = coalesce(nullif($3, ''), failure_reason)` + extra + ` where id = $1`
			_, err := tx.Exec(ctx, q, append([]any{a.ID, status, pp.FailureReason}, args...)...)
			return err
		}
		setW := func(status, extra string, args ...any) error {
			q := `update payouts.withdrawals set status = $2` + extra + ` where id = $1`
			_, err := tx.Exec(ctx, q, append([]any{w.ID, status}, args...)...)
			tr.WithdrawalStatus = status
			return err
		}
		feeBeans := ledger.PayoutFeeBeans(w.Beans, w.AmountPaise, w.FeePaise)
		switch pp.Status {
		case payouts.PayoutQueued, payouts.PayoutPending, payouts.PayoutProcessing:
			if err := set(pp.Status, ""); err != nil {
				return err
			}
		case payouts.PayoutProcessed:
			entryID, _, err := PostEntry(ctx, tx, ledger.PayoutAttemptPaid(w.HostID, w.ID, a.ID, w.Beans, feeBeans, at))
			if err != nil {
				return err
			}
			if err := set(pp.Status, `, paid_entry_id = $4, settled_at = $5`, entryID, at); err != nil {
				return err
			}
			if err := setW(payouts.WPaid, `, paid_at = $3, settle_entry_id = $4, provider_ref = $5`, at, entryID, nullIfEmpty(pp.ID)); err != nil {
				return err
			}
		case payouts.PayoutReversed:
			extra, args := `, settled_at = $4`, []any{at}
			if a.Status == payouts.PayoutProcessed {
				entryID, _, err := PostEntry(ctx, tx, ledger.PayoutAttemptReversed(w.HostID, w.ID, a.ID, w.Beans, feeBeans, at))
				if err != nil {
					return err
				}
				extra, args = `, settled_at = $4, reversal_entry_id = $5`, []any{at, entryID}
			}
			if err := set(pp.Status, extra, args...); err != nil {
				return err
			}
			if err := setW(payouts.WAttention, `, paid_at = null, failure_code = $3`, "reversed"); err != nil {
				return err
			}
		default: // failed | rejected | cancelled
			if err := set(pp.Status, `, settled_at = $4`, at); err != nil {
				return err
			}
			if err := setW(payouts.WAttention, `, failure_code = $3`, pp.Status); err != nil {
				return err
			}
		}
		tr.To, tr.Changed = pp.Status, true
		return InsertAudit(ctx, tx, actor, "payouts.attempt_"+pp.Status, w.ID, map[string]any{
			"attempt_id": a.ID, "from": a.Status, "provider_payout_id": pp.ID, "utr": pp.UTR, "failure_reason": pp.FailureReason})
	})
	return tr, err
}

// ---------------------------------------------------------------- reconciliation

func (r PayoutsRepo) PendingBalanceMismatches(ctx context.Context) ([]payouts.PendingMismatch, error) {
	rows, err := r.Pool.Query(ctx, `
		with pend as (
		  select a.owner_user_id as host, b.balance
		    from ledger.accounts a join ledger.balances b on b.account_id = a.id
		   where a.kind = 'bean_payout_pending'),
		w as (select host_id, sum(beans) as s from payouts.withdrawals where status in `+openStatuses+` group by host_id)
		select coalesce(pend.host, w.host_id)::text, coalesce(pend.balance, 0), coalesce(w.s, 0)
		  from pend full join w on w.host_id = pend.host
		 where coalesce(pend.balance, 0) <> coalesce(w.s, 0)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []payouts.PendingMismatch
	for rows.Next() {
		var m payouts.PendingMismatch
		if err := rows.Scan(&m.HostID, &m.Ledger, &m.Withdrawals); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r PayoutsRepo) PaidWithoutEntry(ctx context.Context) ([]string, error) {
	rows, err := r.Pool.Query(ctx, `
		select w.id::text from payouts.withdrawals w
		 where w.status = 'paid' and w.settle_entry_id is null
		   and not exists (select 1 from payouts.payout_attempts a where a.withdrawal_id = w.id and a.status = 'processed' and a.paid_entry_id is not null)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (r PayoutsRepo) PayoutTotals(ctx context.Context, from, to time.Time) (map[string]any, error) {
	var paidN, paidPaise, fees, tax, reversedN, failedN, requestedN, requestedBeans int64
	err := r.Pool.QueryRow(ctx, `
		select count(*) filter (where status = 'processed'),
		       coalesce(sum(amount_paise) filter (where status = 'processed'), 0),
		       coalesce(sum(fees_paise) filter (where status in ('processed','reversed')), 0),
		       coalesce(sum(tax_paise) filter (where status in ('processed','reversed')), 0),
		       count(*) filter (where status = 'reversed'),
		       count(*) filter (where status in ('failed','rejected','cancelled'))
		  from payouts.payout_attempts where updated_at >= $1 and updated_at < $2`, from, to).
		Scan(&paidN, &paidPaise, &fees, &tax, &reversedN, &failedN)
	if err != nil {
		return nil, err
	}
	if err := r.Pool.QueryRow(ctx, `select count(*), coalesce(sum(beans), 0) from payouts.withdrawals where requested_at >= $1 and requested_at < $2`,
		from, to).Scan(&requestedN, &requestedBeans); err != nil {
		return nil, err
	}
	return map[string]any{"payouts_processed": paidN, "payouts_processed_paise": paidPaise, "payout_fees_paise": fees,
		"payout_fee_tax_paise": tax, "payouts_reversed": reversedN, "payouts_failed": failedN,
		"withdrawals_requested": requestedN, "withdrawals_requested_beans": requestedBeans}, nil
}

// ---------------------------------------------------------------- finance read models

const adminWithdrawalCols = `w.id::text, w.host_id::text, pr.display_name, w.beans, w.amount_paise, w.tds_paise, w.fee_paise, w.status, w.requested_at,
	w.reviewed_by::text, w.reviewed_at, w.review_note, w.paid_at, b.method, b.account_last4, b.vpa_masked,
	coalesce(b.name_verified and b.status = 'active', false), h.kyc_state, h.verification_status, h.state, ac.status, la.status, la.failure_reason`

const adminWithdrawalFrom = ` from payouts.withdrawals w
	left join identity.profiles pr on pr.user_id = w.host_id
	left join payouts.beneficiaries b on b.host_id = w.host_id
	left join hosting.hosts h on h.user_id = w.host_id
	left join identity.accounts ac on ac.id = w.host_id
	left join lateral (select status, failure_reason from payouts.payout_attempts x where x.withdrawal_id = w.id
	                   order by x.created_at desc limit 1) la on true `

func scanAdminWithdrawal(row pgx.Row) (payouts.AdminWithdrawalRow, error) {
	var x payouts.AdminWithdrawalRow
	err := row.Scan(&x.Id, &x.HostId, &x.HostName, &x.Beans, &x.AmountPaise, &x.TdsPaise, &x.FeePaise, &x.Status, &x.RequestedAt,
		&x.ReviewedBy, &x.ReviewedAt, &x.ReviewNote, &x.PaidAt, &x.Method, &x.AccountLast4, &x.VPA, &x.PayoutVerified,
		&x.KycState, &x.Verification, &x.HostState, &x.AccountStatus, &x.LastAttemptStat, &x.LastFailure)
	return x, err
}

func (r PayoutsRepo) AdminWithdrawals(ctx context.Context, f payouts.AdminWithdrawalFilter) ([]payouts.AdminWithdrawalRow, string, error) {
	cur, err := DecodeCursor(f.Cursor)
	if err != nil || (cur != nil && !isUUIDString(cur.ID)) {
		return nil, "", payouts.ErrBadCursor
	}
	args := []any{f.Limit + 1}
	where := "where true"
	if f.Status != "" {
		args = append(args, f.Status)
		where += " and w.status = $" + itoa(len(args))
	}
	if f.HostID != "" {
		if !isUUIDString(f.HostID) {
			return nil, "", nil
		}
		args = append(args, f.HostID)
		where += " and w.host_id = $" + itoa(len(args)) + "::uuid"
	}
	if cur != nil {
		args = append(args, cur.At, cur.ID)
		where += " and (w.requested_at, w.id) < ($" + itoa(len(args)-1) + ", $" + itoa(len(args)) + "::uuid)"
	}
	rows, err := r.Pool.Query(ctx, `select `+adminWithdrawalCols+adminWithdrawalFrom+where+` order by w.requested_at desc, w.id desc limit $1`, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var out []payouts.AdminWithdrawalRow
	for rows.Next() {
		x, err := scanAdminWithdrawal(rows)
		if err != nil {
			return nil, "", err
		}
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > f.Limit {
		out = out[:f.Limit]
		last := out[len(out)-1]
		next = EncodeCursor(last.RequestedAt, last.Id)
	}
	return out, next, nil
}

func (r PayoutsRepo) AdminWithdrawalDetail(ctx context.Context, id string) (payouts.AdminWithdrawalDetail, bool, error) {
	var d payouts.AdminWithdrawalDetail
	if !isUUIDString(id) {
		return d, false, nil
	}
	x, err := scanAdminWithdrawal(r.Pool.QueryRow(ctx, `select `+adminWithdrawalCols+adminWithdrawalFrom+` where w.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return d, false, nil
	}
	if err != nil {
		return d, false, err
	}
	d.Withdrawal, d.Attempts, d.Audit = x, []payouts.AdminAttempt{}, []payouts.AdminAuditEvent{}
	rows, err := r.Pool.Query(ctx, `
		select a.id::text, a.provider, a.provider_payout_id, a.status, a.mode, a.amount_paise, a.fees_paise, a.tax_paise, a.utr,
		       a.failure_reason, a.initiated_by::text, a.created_at, a.settled_at, coalesce(w.fund_account_id, '')
		  from payouts.payout_attempts a join payouts.withdrawals w on w.id = a.withdrawal_id
		 where a.withdrawal_id = $1 order by a.created_at`, id)
	if err != nil {
		return d, false, err
	}
	for rows.Next() {
		var a payouts.AdminAttempt
		var fundAccount string
		if err := rows.Scan(&a.Id, &a.Provider, &a.ProviderPayoutId, &a.Status, &a.Mode, &a.AmountPaise, &a.FeesPaise, &a.TaxPaise, &a.UTR,
			&a.FailureReason, &a.InitiatedBy, &a.CreatedAt, &a.SettledAt, &fundAccount); err != nil {
			rows.Close()
			return d, false, err
		}
		// Manual payouts: the service reads the destination snapshotted at
		// approval, so finance pays exactly that.
		a.FundAccountID = fundAccount
		d.Attempts = append(d.Attempts, a)
	}
	rows.Close()
	rows, err = r.Pool.Query(ctx, `select at, actor, action, target, details from audit.events where target = $1 order by at desc limit 100`, id)
	if err != nil {
		return d, false, err
	}
	for rows.Next() {
		var a payouts.AdminAuditEvent
		var raw []byte
		if err := rows.Scan(&a.At, &a.Actor, &a.Action, &a.Target, &raw); err != nil {
			rows.Close()
			return d, false, err
		}
		_ = json.Unmarshal(raw, &a.Details)
		d.Audit = append(d.Audit, a)
	}
	rows.Close()
	if err := r.Pool.QueryRow(ctx, `
		select coalesce(sum(b.balance) filter (where a.kind = 'bean_available'), 0),
		       coalesce(sum(b.balance) filter (where a.kind = 'bean_payout_pending'), 0)
		  from ledger.accounts a join ledger.balances b on b.account_id = a.id
		 where a.owner_user_id = $1`, x.HostId).Scan(&d.BeansAvailable, &d.BeansPayoutPending); err != nil {
		return d, false, err
	}
	return d, true, nil
}

func (r PayoutsRepo) AdminBeneficiaries(ctx context.Context, f payouts.AdminBeneficiaryFilter) ([]payouts.AdminBeneficiaryRow, string, error) {
	cur, err := DecodeCursor(f.Cursor)
	if err != nil || (cur != nil && !isUUIDString(cur.ID)) {
		return nil, "", payouts.ErrBadCursor
	}
	args := []any{f.Limit + 1}
	where := "where b.method is not null"
	switch f.Status {
	case "pending_review":
		where += " and b.name_review = 'pending' and b.status = 'active'"
	case "verified":
		where += " and b.name_verified and b.status = 'active'"
	case "failed":
		where += " and (b.validation_status = 'failed' or b.validation_account_status = 'invalid' or b.name_review = 'rejected')"
	}
	if f.HostID != "" {
		if !isUUIDString(f.HostID) {
			return nil, "", nil
		}
		args = append(args, f.HostID)
		where += " and b.host_id = $" + itoa(len(args)) + "::uuid"
	}
	if cur != nil {
		args = append(args, cur.At, cur.ID)
		where += " and (b.updated_at, b.host_id) < ($" + itoa(len(args)-1) + ", $" + itoa(len(args)) + "::uuid)"
	}
	rows, err := r.Pool.Query(ctx, `
		select b.host_id::text, pr.display_name, h.kyc_state, b.method, b.holder_name, b.account_last4, b.ifsc, b.vpa_masked,
		       b.validation_status, b.validation_account_status, b.registered_name, b.name_review,
		       b.name_verified and b.status = 'active', b.status, b.reviewed_by::text, b.reviewed_at, b.updated_at
		  from payouts.beneficiaries b
		  left join identity.profiles pr on pr.user_id = b.host_id
		  left join hosting.hosts h on h.user_id = b.host_id `+where+`
		 order by b.updated_at desc, b.host_id desc limit $1`, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var out []payouts.AdminBeneficiaryRow
	for rows.Next() {
		var x payouts.AdminBeneficiaryRow
		if err := rows.Scan(&x.HostId, &x.HostName, &x.KycState, &x.Method, &x.HolderName, &x.AccountLast4, &x.IFSC, &x.VPA,
			&x.ValidationStatus, &x.AccountStatus, &x.RegisteredName, &x.NameReview, &x.Verified, &x.Status, &x.ReviewedBy,
			&x.ReviewedAt, &x.UpdatedAt); err != nil {
			return nil, "", err
		}
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > f.Limit {
		out = out[:f.Limit]
		last := out[len(out)-1]
		next = EncodeCursor(last.UpdatedAt, last.HostId)
	}
	return out, next, nil
}
