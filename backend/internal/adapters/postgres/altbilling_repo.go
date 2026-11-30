package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"dashuri/backend/internal/modules/purchases"
)

// Google Play user choice billing reporting queue (commerce.play_alt_billing_reports).

func enqueueAltReport(ctx context.Context, q Querier, r purchases.AltBillingReport) error {
	_, err := q.Exec(ctx, `
		insert into commerce.play_alt_billing_reports (order_id, kind, refund_id, external_transaction_id, status, request, due_at, next_attempt_at)
		values ($1, $2, $3, $4, 'pending', $5, $6, $7)
		on conflict (order_id, kind, coalesce(refund_id, '')) do nothing`,
		r.OrderID, r.Kind, nullIfEmpty(r.RefundID), r.ExternalTransactionID, []byte(r.Request), r.DueAt, r.NextAttemptAt)
	return err
}

func (r PurchasesRepo) EnqueueAltBillingReport(ctx context.Context, rep purchases.AltBillingReport) error {
	return enqueueAltReport(ctx, r.Pool, rep)
}

const altCols = `id::text, order_id, kind, coalesce(refund_id, ''), external_transaction_id, status, request, due_at, attempts, next_attempt_at`

func scanAlt(row pgx.Row) (purchases.AltBillingReport, error) {
	var a purchases.AltBillingReport
	var req []byte
	err := row.Scan(&a.ID, &a.OrderID, &a.Kind, &a.RefundID, &a.ExternalTransactionID, &a.Status, &req, &a.DueAt, &a.Attempts, &a.NextAttemptAt)
	a.Request = req
	return a, err
}

// ClaimDueAltBillingReport locks one due report (SKIP LOCKED, so parallel
// workers never send the same report at once), runs claim, and stores the
// outcome in the same transaction.
func (r PurchasesRepo) ClaimDueAltBillingReport(ctx context.Context, now time.Time, claim func(purchases.AltBillingReport) purchases.AltBillingOutcome) (bool, error) {
	found := false
	err := r.Tx.WithTx(ctx, pgx.ReadCommitted, func(tx pgx.Tx) error {
		a, err := scanAlt(tx.QueryRow(ctx, `select `+altCols+` from commerce.play_alt_billing_reports
			where status in ('pending', 'retrying') and next_attempt_at <= $1
			order by (kind = 'refund'), due_at limit 1 for update skip locked`, now))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		out := claim(a)
		var resp []byte
		if len(out.Response) > 0 {
			resp = out.Response
		}
		if _, err := tx.Exec(ctx, `
			update commerce.play_alt_billing_reports
			   set status = $2, attempts = attempts + 1, last_error = $3,
			       next_attempt_at = coalesce($4, next_attempt_at),
			       google_response = coalesce($5, google_response),
			       google_transaction_state = coalesce(nullif($6, ''), google_transaction_state),
			       reported_at = case when $2 = 'reported' then now() else reported_at end
			 where id = $1`, a.ID, out.Status, nullIfEmpty(out.HTTPError), nullTime(out.NextAttemptAt), resp, out.TransactionState); err != nil {
			return err
		}
		action := "play_alt_billing.report_" + out.Status
		return InsertAudit(ctx, tx, "system:report-play-alternative-billing", action, a.OrderID, map[string]any{
			"report_id": a.ID, "kind": a.Kind, "refund_id": a.RefundID, "attempt": a.Attempts + 1, "error": out.HTTPError,
			"transaction_state": out.TransactionState, "overdue": now.After(a.DueAt)})
	})
	return found, err
}

func nullTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func (r PurchasesRepo) AltBillingReport(ctx context.Context, id string) (purchases.AltBillingReport, bool, error) {
	if !isUUIDString(id) {
		return purchases.AltBillingReport{}, false, nil
	}
	a, err := scanAlt(r.Pool.QueryRow(ctx, `select `+altCols+` from commerce.play_alt_billing_reports where id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return a, false, nil
	}
	return a, err == nil, err
}

func (r PurchasesRepo) RetryAltBillingReport(ctx context.Context, id, staffID, note string) error {
	return r.Tx.WithTx(ctx, pgx.ReadCommitted, func(tx pgx.Tx) error {
		var orderID string
		err := tx.QueryRow(ctx, `update commerce.play_alt_billing_reports set status = 'retrying', next_attempt_at = now()
			where id = $1 and status = 'failed' returning order_id`, id).Scan(&orderID)
		if errors.Is(err, pgx.ErrNoRows) {
			return purchases.ErrReportNotFailed
		}
		if err != nil {
			return err
		}
		return InsertAudit(ctx, tx, staffID, "play_alt_billing.report_manual_retry", orderID, map[string]any{"report_id": id, "note": note})
	})
}

func (r PurchasesRepo) AltTransactionReported(ctx context.Context, orderID string) (bool, error) {
	var ok bool
	err := r.Pool.QueryRow(ctx, `select exists (select 1 from commerce.play_alt_billing_reports
		where order_id = $1 and kind = 'transaction' and status = 'reported')`, orderID).Scan(&ok)
	return ok, err
}

func (r PurchasesRepo) MissingAltTransactionReports(ctx context.Context, from, to time.Time) ([]string, error) {
	rows, err := r.Pool.Query(ctx, `
		select o.order_id from commerce.gateway_orders o
		 where o.channel = 'play_user_choice' and o.state = 'credited' and o.created_at >= $1 and o.created_at < $2
		   and not exists (select 1 from commerce.play_alt_billing_reports a where a.order_id = o.order_id and a.kind = 'transaction')`, from, to)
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

// ProblemAltReports: report ids (order:kind:refund) that are past due and not
// reported, and those Google rejected.
func (r PurchasesRepo) ProblemAltReports(ctx context.Context, now time.Time) (overdue, failed []string, err error) {
	rows, err := r.Pool.Query(ctx, `
		select order_id || ':' || kind || coalesce(':' || refund_id, ''), status = 'failed'
		  from commerce.play_alt_billing_reports
		 where status = 'failed' or (status in ('pending', 'retrying') and due_at < $1)`, now)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var ref string
		var isFailed bool
		if err := rows.Scan(&ref, &isFailed); err != nil {
			return nil, nil, err
		}
		if isFailed {
			failed = append(failed, ref)
		} else {
			overdue = append(overdue, ref)
		}
	}
	return overdue, failed, rows.Err()
}
