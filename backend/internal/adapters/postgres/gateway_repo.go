package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"dashuri/backend/internal/modules/purchases"
)

// Gateway (Razorpay) persistence for PurchasesRepo: commerce.gateway_* and
// the finance inbox / reconciliation tables.

var (
	_ purchases.ReconRecorder        = PurchasesRepo{}
	_ purchases.GatewayLedgerChecker = PurchasesRepo{}
	_ purchases.AdminReadModel       = PurchasesRepo{}
)

func (r PurchasesRepo) fin() FinanceStore { return FinanceStore{Pool: r.Pool} }

func (r PurchasesRepo) BeginWebhook(ctx context.Context, provider, eventID, eventType, entityID string, payload []byte) (bool, error) {
	return r.fin().BeginWebhook(ctx, provider, eventID, eventType, entityID, payload)
}
func (r PurchasesRepo) FinishWebhook(ctx context.Context, provider, eventID, outcome, errText string) error {
	return r.fin().FinishWebhook(ctx, provider, eventID, outcome, errText)
}
func (r PurchasesRepo) StartReconRun(ctx context.Context, kind string, from, to time.Time) (string, error) {
	return r.fin().StartReconRun(ctx, kind, from, to)
}
func (r PurchasesRepo) AddReconItem(ctx context.Context, runID, kind, provider, ref string, d map[string]any) (bool, error) {
	return r.fin().AddReconItem(ctx, runID, kind, provider, ref, d)
}
func (r PurchasesRepo) FinishReconRun(ctx context.Context, runID, status string, checked, n int, sum map[string]any, errText string) error {
	return r.fin().FinishReconRun(ctx, runID, status, checked, n, sum, errText)
}

func (r PurchasesRepo) InsertGatewayOrder(ctx context.Context, o purchases.GatewayOrderRecord) error {
	_, err := r.Pool.Exec(ctx, `
		insert into commerce.gateway_orders (order_id, provider, user_id, product_id, amount_paise, currency, diamonds,
		                                     environment, state, created_at, expires_at, channel, play_external_transaction_token, billing_state)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`,
		o.OrderID, o.Provider, o.UserID, o.ProductID, o.AmountPaise, o.Currency, o.Diamonds, o.Environment, o.State, o.CreatedAt, o.ExpiresAt,
		o.Channel, nullIfEmpty(o.PlayToken), nullIfEmpty(o.BillingState))
	if IsUniqueViolation(err, "gateway_orders_play_external_transaction_token_key") {
		return purchases.ErrTokenUsed
	}
	return err
}

func (r PurchasesRepo) SetGatewayProviderOrder(ctx context.Context, orderID, providerOrderID string) error {
	_, err := r.Pool.Exec(ctx, `update commerce.gateway_orders set provider_order_id = $2 where order_id = $1`, orderID, providerOrderID)
	return err
}

const gatewayCols = `o.order_id, o.provider, coalesce(o.provider_order_id, ''), o.user_id::text, o.product_id, o.amount_paise, o.currency,
	o.diamonds, o.environment, o.state, coalesce(o.purchase_id::text, ''), coalesce(o.paid_payment_id, ''), coalesce(o.failure_reason, ''),
	o.refunded_paise, o.refund_state, o.dispute_state, o.created_at, o.expires_at, o.credited_at,
	o.channel, coalesce(o.play_external_transaction_token, ''), coalesce(o.billing_state, '')`

func scanGateway(row pgx.Row) (purchases.GatewayOrderRecord, error) {
	var o purchases.GatewayOrderRecord
	err := row.Scan(&o.OrderID, &o.Provider, &o.ProviderOrderID, &o.UserID, &o.ProductID, &o.AmountPaise, &o.Currency,
		&o.Diamonds, &o.Environment, &o.State, &o.PurchaseID, &o.PaidPaymentID, &o.FailureReason,
		&o.RefundedPaise, &o.RefundState, &o.DisputeState, &o.CreatedAt, &o.ExpiresAt, &o.CreditedAt,
		&o.Channel, &o.PlayToken, &o.BillingState)
	return o, err
}

func (r PurchasesRepo) oneGateway(ctx context.Context, where string, arg any) (purchases.GatewayOrderRecord, bool, error) {
	o, err := scanGateway(r.Pool.QueryRow(ctx, `select `+gatewayCols+` from commerce.gateway_orders o `+where, arg))
	if errors.Is(err, pgx.ErrNoRows) {
		return o, false, nil
	}
	return o, err == nil, err
}

func (r PurchasesRepo) GatewayOrder(ctx context.Context, orderID string) (purchases.GatewayOrderRecord, bool, error) {
	return r.oneGateway(ctx, `where o.order_id = $1`, orderID)
}

func (r PurchasesRepo) GatewayOrderByProviderID(ctx context.Context, id string) (purchases.GatewayOrderRecord, bool, error) {
	return r.oneGateway(ctx, `where o.provider_order_id = $1`, id)
}

func (r PurchasesRepo) GatewayOrderByPaymentID(ctx context.Context, paymentID string) (purchases.GatewayOrderRecord, bool, error) {
	return r.oneGateway(ctx, `join commerce.gateway_payments p on p.order_id = o.order_id where p.provider_payment_id = $1`, paymentID)
}

func (r PurchasesRepo) SetGatewayOrderState(ctx context.Context, orderID, state, reason string) error {
	_, err := r.Pool.Exec(ctx, `
		update commerce.gateway_orders set state = $2, failure_reason = $3
		 where order_id = $1 and state = 'created'`, orderID, state, nullIfEmpty(reason))
	return err
}

func (r PurchasesRepo) gatewayList(ctx context.Context, sql string, args ...any) ([]purchases.GatewayOrderRecord, error) {
	rows, err := r.Pool.Query(ctx, `select `+gatewayCols+` from commerce.gateway_orders o `+sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []purchases.GatewayOrderRecord
	for rows.Next() {
		o, err := scanGateway(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (r PurchasesRepo) OpenGatewayOrders(ctx context.Context, limit int) ([]purchases.GatewayOrderRecord, error) {
	return r.gatewayList(ctx, `where o.state = 'created' order by o.created_at limit $1`, limit)
}

func (r PurchasesRepo) GatewayOrdersBetween(ctx context.Context, from, to time.Time, limit int) ([]purchases.GatewayOrderRecord, error) {
	return r.gatewayList(ctx, `where o.created_at >= $1 and o.created_at < $2 order by o.created_at limit $3`, from, to, limit)
}

func (r PurchasesRepo) CountGatewayOrdersSince(ctx context.Context, userID string, since time.Time) (int, error) {
	var n int
	err := r.Pool.QueryRow(ctx, `select count(*) from commerce.gateway_orders where user_id = $1 and created_at >= $2`, userID, since).Scan(&n)
	return n, err
}

func (r PurchasesRepo) UpsertGatewayPayment(ctx context.Context, provider, orderID string, p purchases.GatewayPayment) error {
	var created *time.Time
	if !p.CreatedAt.IsZero() {
		created = &p.CreatedAt
	}
	_, err := r.Pool.Exec(ctx, `
		insert into commerce.gateway_payments (provider_payment_id, provider, order_id, status, method, amount_paise, currency,
		    fee_paise, tax_paise, amount_refunded_paise, error_code, error_reason, provider_created_at, captured_at)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, case when $14 then now() end)
		on conflict (provider_payment_id) do update set
		    status = excluded.status, method = coalesce(excluded.method, commerce.gateway_payments.method),
		    fee_paise = coalesce(excluded.fee_paise, commerce.gateway_payments.fee_paise),
		    tax_paise = coalesce(excluded.tax_paise, commerce.gateway_payments.tax_paise),
		    amount_refunded_paise = excluded.amount_refunded_paise,
		    error_code = excluded.error_code, error_reason = excluded.error_reason,
		    captured_at = coalesce(commerce.gateway_payments.captured_at, excluded.captured_at),
		    last_synced_at = now()
		 where commerce.gateway_payments.order_id = excluded.order_id`,
		p.ID, provider, orderID, p.Status, nullIfEmpty(p.Method), p.AmountPaise, p.Currency, p.FeePaise, p.TaxPaise,
		p.AmountRefundedPaise, nullIfEmpty(p.ErrorCode), nullIfEmpty(p.ErrorReason), created, p.Captured)
	return err
}

func (r PurchasesRepo) GatewayPayments(ctx context.Context, orderID string) ([]purchases.GatewayPayment, error) {
	rows, err := r.Pool.Query(ctx, `
		select provider_payment_id, status, coalesce(method, ''), amount_paise, currency, fee_paise, tax_paise,
		       amount_refunded_paise, captured_at is not null, coalesce(error_code, ''), coalesce(error_reason, '')
		  from commerce.gateway_payments where order_id = $1 order by first_seen_at`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []purchases.GatewayPayment
	for rows.Next() {
		var p purchases.GatewayPayment
		if err := rows.Scan(&p.ID, &p.Status, &p.Method, &p.AmountPaise, &p.Currency, &p.FeePaise, &p.TaxPaise,
			&p.AmountRefundedPaise, &p.Captured, &p.ErrorCode, &p.ErrorReason); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r PurchasesRepo) UpsertRefund(ctx context.Context, provider, orderID string, f purchases.GatewayRefund, initiatedBy, reason string) error {
	status := f.Status
	switch status {
	case purchases.RefundPending, purchases.RefundProcessed, purchases.RefundFailed:
	default:
		status = purchases.RefundPending
	}
	_, err := r.Pool.Exec(ctx, `
		insert into commerce.gateway_refunds (provider_refund_id, provider, provider_payment_id, order_id, amount_paise, status,
		                                      initiated_by, reason, processed_at)
		values ($1, $2, $3, $4, $5, $6, $7, $8, case when $6 = 'processed' then now() end)
		on conflict (provider_refund_id) do update set
		    status = excluded.status,
		    processed_at = coalesce(commerce.gateway_refunds.processed_at, excluded.processed_at)`,
		f.ID, provider, f.PaymentID, orderID, f.AmountPaise, status, initiatedBy, nullIfEmpty(reason))
	return err
}

func (r PurchasesRepo) Refunds(ctx context.Context, orderID string) ([]purchases.RefundRecord, error) {
	rows, err := r.Pool.Query(ctx, `
		select provider_refund_id, provider_payment_id, order_id, amount_paise, status, initiated_by, reason, created_at
		  from commerce.gateway_refunds where order_id = $1 order by created_at`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []purchases.RefundRecord
	for rows.Next() {
		var f purchases.RefundRecord
		if err := rows.Scan(&f.ProviderRefundID, &f.ProviderPaymentID, &f.OrderID, &f.AmountPaise, &f.Status, &f.InitiatedBy,
			&f.Reason, &f.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (r PurchasesRepo) ApplyRefundTotals(ctx context.Context, orderID string) (int64, string, error) {
	var paise int64
	var state string
	err := r.Pool.QueryRow(ctx, `
		with t as (select coalesce(sum(amount_paise), 0) s from commerce.gateway_refunds where order_id = $1 and status = 'processed')
		update commerce.gateway_orders o
		   set refunded_paise = least(t.s, o.amount_paise),
		       refund_state = case when t.s = 0 then 'none' when t.s >= o.amount_paise then 'full' else 'partial' end
		  from t where o.order_id = $1
		returning o.refunded_paise, o.refund_state`, orderID).Scan(&paise, &state)
	return paise, state, err
}

func (r PurchasesRepo) UpsertDispute(ctx context.Context, provider, orderID string, d purchases.GatewayDispute) error {
	_, err := r.Pool.Exec(ctx, `
		insert into commerce.gateway_disputes (provider_dispute_id, provider, provider_payment_id, order_id, amount_paise, status,
		                                       phase, reason_code, respond_by)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		on conflict (provider_dispute_id) do update set status = excluded.status, phase = excluded.phase,
		    amount_paise = excluded.amount_paise, respond_by = excluded.respond_by`,
		d.ID, provider, d.PaymentID, nullIfEmpty(orderID), d.AmountPaise, d.Status, nullIfEmpty(d.Phase), nullIfEmpty(d.ReasonCode), d.RespondBy)
	return err
}

func (r PurchasesRepo) SetDisputeState(ctx context.Context, orderID, state string) error {
	_, err := r.Pool.Exec(ctx, `update commerce.gateway_orders set dispute_state = $2 where order_id = $1`, orderID, state)
	return err
}

// GatewayLedgerMismatches: credited orders in the window whose purchase has
// no purchase_credit entry, or whose entry credits a different number of
// Diamonds to the buyer than the order.
func (r PurchasesRepo) GatewayLedgerMismatches(ctx context.Context, from, to time.Time) ([]string, error) {
	rows, err := r.Pool.Query(ctx, `
		select o.order_id
		  from commerce.gateway_orders o
		  join commerce.purchases p on p.id = o.purchase_id
		  left join lateral (
		        select coalesce(sum(po.amount), 0) credited
		          from ledger.postings po
		          join ledger.accounts a on a.id = po.account_id
		         where po.entry_id = p.credit_entry_id and a.owner_user_id = o.user_id and a.kind = 'diamond_purchased'
		       ) l on true
		 where o.state = 'credited' and o.created_at >= $1 and o.created_at < $2
		   and (p.credit_entry_id is null or l.credited <> o.diamonds or p.diamonds <> o.diamonds)`, from, to)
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

func (r PurchasesRepo) PurchaseHistory(ctx context.Context, userID, cursor string, limit int) ([]purchases.PurchaseHistoryItem, string, error) {
	cur, err := DecodeCursor(cursor)
	if err != nil || (cur != nil && !isUUIDString(cur.ID)) {
		return nil, "", purchases.ErrBadCursor
	}
	args := []any{userID, limit + 1}
	cond := ""
	if cur != nil {
		cond = `and (p.created_at, p.id) < ($3, $4::uuid)`
		args = append(args, cur.At, cur.ID)
	}
	rows, err := r.Pool.Query(ctx, `
		select p.id::text, p.product_id, p.diamonds, p.price_paise, p.rail, p.state, g.order_id, p.created_at, g.refund_state
		  from commerce.purchases p
		  left join commerce.gateway_orders g on g.purchase_id = p.id
		 where p.user_id = $1 `+cond+` order by p.created_at desc, p.id desc limit $2`, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var out []purchases.PurchaseHistoryItem
	for rows.Next() {
		var it purchases.PurchaseHistoryItem
		if err := rows.Scan(&it.PurchaseId, &it.ProductId, &it.Diamonds, &it.PricePaise, &it.Rail, &it.State, &it.OrderId,
			&it.CreatedAt, &it.RefundState); err != nil {
			return nil, "", err
		}
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		last := out[len(out)-1]
		next = EncodeCursor(last.CreatedAt, last.PurchaseId)
	}
	return out, next, nil
}

// ---------------------------------------------------------------- finance read models

const adminOrderCols = `o.order_id, o.provider, o.provider_order_id, o.user_id::text, pr.display_name, o.product_id, o.amount_paise,
	o.diamonds, o.environment, o.state, o.failure_reason, o.paid_payment_id, gp.method, gp.fee_paise, gp.tax_paise,
	o.refunded_paise, o.refund_state, o.dispute_state, o.created_at, o.credited_at,
	o.channel, o.billing_state, ar.status, ar.due_at, ar.reported_at,
	coalesce(ar.status in ('pending', 'retrying') and ar.due_at < now(), false)`

const adminOrderFrom = ` from commerce.gateway_orders o
	left join identity.profiles pr on pr.user_id = o.user_id
	left join commerce.gateway_payments gp on gp.provider_payment_id = o.paid_payment_id
	left join commerce.play_alt_billing_reports ar on ar.order_id = o.order_id and ar.kind = 'transaction' `

func scanAdminOrder(row pgx.Row) (purchases.AdminOrderRow, error) {
	var o purchases.AdminOrderRow
	err := row.Scan(&o.OrderId, &o.Provider, &o.ProviderOrderId, &o.UserId, &o.DisplayName, &o.ProductId, &o.AmountPaise,
		&o.Diamonds, &o.Environment, &o.State, &o.FailureReason, &o.PaidPaymentId, &o.Method, &o.FeePaise, &o.TaxPaise,
		&o.RefundedPaise, &o.RefundState, &o.DisputeState, &o.CreatedAt, &o.CreditedAt,
		&o.Channel, &o.BillingState, &o.ReportStatus, &o.ReportDueAt, &o.ReportedAt, &o.ReportOverdue)
	return o, err
}

func (r PurchasesRepo) AdminOrders(ctx context.Context, f purchases.AdminOrderFilter) ([]purchases.AdminOrderRow, string, error) {
	cur, err := DecodeCursor(f.Cursor)
	if err != nil {
		return nil, "", purchases.ErrBadCursor
	}
	args := []any{f.Limit + 1}
	where := "where true"
	switch f.State {
	case "":
	case "refunded":
		where += " and o.refund_state <> 'none'"
	case "disputed":
		where += " and o.dispute_state <> 'none'"
	default:
		args = append(args, f.State)
		where += " and o.state = $2"
	}
	if f.Channel != "" {
		args = append(args, f.Channel)
		where += " and o.channel = $" + itoa(len(args))
	}
	switch f.Reporting {
	case "":
	case "overdue":
		where += " and ar.status in ('pending', 'retrying') and ar.due_at < now()"
	default:
		args = append(args, f.Reporting)
		where += " and ar.status = $" + itoa(len(args))
	}
	if f.Query != "" {
		args = append(args, f.Query)
		n := itoa(len(args))
		where += ` and (o.order_id = $` + n + ` or o.provider_order_id = $` + n + ` or o.paid_payment_id = $` + n +
			` or o.user_id::text = $` + n + ` or exists (select 1 from commerce.gateway_payments x where x.order_id = o.order_id and x.provider_payment_id = $` + n + `))`
	}
	if cur != nil {
		args = append(args, cur.At, cur.ID)
		where += ` and (o.created_at, o.order_id) < ($` + itoa(len(args)-1) + `, $` + itoa(len(args)) + `)`
	}
	rows, err := r.Pool.Query(ctx, `select `+adminOrderCols+adminOrderFrom+where+` order by o.created_at desc, o.order_id desc limit $1`, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var out []purchases.AdminOrderRow
	for rows.Next() {
		o, err := scanAdminOrder(rows)
		if err != nil {
			return nil, "", err
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > f.Limit {
		out = out[:f.Limit]
		last := out[len(out)-1]
		next = EncodeCursor(last.CreatedAt, last.OrderId)
	}
	return out, next, nil
}

func (r PurchasesRepo) AdminOrderDetail(ctx context.Context, orderID string) (purchases.AdminOrderDetail, bool, error) {
	var d purchases.AdminOrderDetail
	o, err := scanAdminOrder(r.Pool.QueryRow(ctx, `select `+adminOrderCols+adminOrderFrom+` where o.order_id = $1`, orderID))
	if errors.Is(err, pgx.ErrNoRows) {
		return d, false, nil
	}
	if err != nil {
		return d, false, err
	}
	d.Order = o
	d.Payments, d.Disputes, d.Webhooks, d.Audit = []purchases.AdminPayment{}, []purchases.AdminDispute{}, []purchases.AdminWebhookEvent{}, []purchases.AdminAuditEvent{}

	rows, err := r.Pool.Query(ctx, `
		select provider_payment_id, status, method, amount_paise, fee_paise, tax_paise, amount_refunded_paise, error_code, error_reason,
		       captured_at, last_synced_at
		  from commerce.gateway_payments where order_id = $1 order by first_seen_at`, orderID)
	if err != nil {
		return d, false, err
	}
	for rows.Next() {
		var p purchases.AdminPayment
		if err := rows.Scan(&p.PaymentId, &p.Status, &p.Method, &p.AmountPaise, &p.FeePaise, &p.TaxPaise, &p.AmountRefundedPaise,
			&p.ErrorCode, &p.ErrorReason, &p.CapturedAt, &p.LastSyncedAt); err != nil {
			rows.Close()
			return d, false, err
		}
		d.Payments = append(d.Payments, p)
	}
	rows.Close()

	if d.Refunds, err = r.Refunds(ctx, orderID); err != nil {
		return d, false, err
	}
	if d.Refunds == nil {
		d.Refunds = []purchases.RefundRecord{}
	}

	rows, err = r.Pool.Query(ctx, `
		select provider_dispute_id, provider_payment_id, amount_paise, status, phase, reason_code, respond_by
		  from commerce.gateway_disputes where order_id = $1 order by created_at`, orderID)
	if err != nil {
		return d, false, err
	}
	for rows.Next() {
		var x purchases.AdminDispute
		if err := rows.Scan(&x.DisputeId, &x.PaymentId, &x.AmountPaise, &x.Status, &x.Phase, &x.ReasonCode, &x.RespondBy); err != nil {
			rows.Close()
			return d, false, err
		}
		d.Disputes = append(d.Disputes, x)
	}
	rows.Close()

	// Webhooks about this order: by payment, refund, dispute or order id.
	rows, err = r.Pool.Query(ctx, `
		select id, provider, event_id, event_type, entity_id, received_at, processed_at, outcome, error, attempts
		  from finance.webhook_events w
		 where w.entity_id = $2
		    or w.entity_id in (select provider_payment_id from commerce.gateway_payments where order_id = $1)
		    or w.entity_id in (select provider_refund_id from commerce.gateway_refunds where order_id = $1)
		    or w.entity_id in (select provider_dispute_id from commerce.gateway_disputes where order_id = $1)
		 order by received_at desc limit 100`, orderID, nullIfEmpty(derefStr(o.ProviderOrderId)))
	if err != nil {
		return d, false, err
	}
	for rows.Next() {
		var w purchases.AdminWebhookEvent
		if err := rows.Scan(&w.Id, &w.Provider, &w.EventId, &w.EventType, &w.EntityId, &w.ReceivedAt, &w.ProcessedAt, &w.Outcome,
			&w.Error, &w.Attempts); err != nil {
			rows.Close()
			return d, false, err
		}
		d.Webhooks = append(d.Webhooks, w)
	}
	rows.Close()

	rows, err = r.Pool.Query(ctx, `
		select at, actor, action, target, details from audit.events
		 where target = $1 or target = (select purchase_id::text from commerce.gateway_orders where order_id = $1)
		 order by at desc limit 100`, orderID)
	if err != nil {
		return d, false, err
	}
	for rows.Next() {
		var a purchases.AdminAuditEvent
		var raw []byte
		if err := rows.Scan(&a.At, &a.Actor, &a.Action, &a.Target, &raw); err != nil {
			rows.Close()
			return d, false, err
		}
		_ = json.Unmarshal(raw, &a.Details)
		d.Audit = append(d.Audit, a)
	}
	rows.Close()

	if d.Reports, err = r.altReports(ctx, `where a.order_id = $1`, []any{orderID}, 50); err != nil {
		return d, false, err
	}

	var entry *string
	if err := r.Pool.QueryRow(ctx, `select p.credit_entry_id::text from commerce.gateway_orders o join commerce.purchases p on p.id = o.purchase_id
		where o.order_id = $1`, orderID).Scan(&entry); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return d, false, err
	}
	d.LedgerEntryId = entry
	return d, true, nil
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func itoa(n int) string { return strconv.Itoa(n) }

func (r PurchasesRepo) altReports(ctx context.Context, where string, args []any, limit int) ([]purchases.AdminAltReport, error) {
	args = append(args, limit)
	rows, err := r.Pool.Query(ctx, `
		select a.id::text, a.order_id, o.user_id::text, o.amount_paise, a.kind, a.refund_id, a.status,
		       a.status in ('pending', 'retrying') and a.due_at < now(), a.due_at, a.attempts, a.next_attempt_at,
		       a.last_error, a.google_transaction_state, a.reported_at, a.request, a.google_response, a.created_at
		  from commerce.play_alt_billing_reports a join commerce.gateway_orders o on o.order_id = a.order_id `+where+`
		 order by a.due_at desc limit $`+itoa(len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []purchases.AdminAltReport{}
	for rows.Next() {
		var a purchases.AdminAltReport
		var req, resp []byte
		if err := rows.Scan(&a.Id, &a.OrderId, &a.UserId, &a.AmountPaise, &a.Kind, &a.RefundId, &a.Status, &a.Overdue, &a.DueAt,
			&a.Attempts, &a.NextAttemptAt, &a.LastError, &a.GoogleTransactionState, &a.ReportedAt, &req, &resp, &a.CreatedAt); err != nil {
			return nil, err
		}
		a.Request = req
		if len(resp) > 0 {
			a.Response = resp
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (r PurchasesRepo) AdminAltReports(ctx context.Context, status string, limit int) ([]purchases.AdminAltReport, error) {
	switch status {
	case "":
		return r.altReports(ctx, `where true`, nil, limit)
	case "overdue":
		return r.altReports(ctx, `where a.status in ('pending', 'retrying') and a.due_at < now()`, nil, limit)
	}
	return r.altReports(ctx, `where a.status = $1`, []any{status}, limit)
}

func (r PurchasesRepo) AdminCredits(ctx context.Context, f purchases.AdminCreditFilter) ([]purchases.AdminCreditRow, string, error) {
	cur, err := DecodeCursor(f.Cursor)
	if err != nil || (cur != nil && !isUUIDString(cur.ID)) {
		return nil, "", purchases.ErrBadCursor
	}
	args := []any{f.Limit + 1}
	where := "where p.state in ('credited', 'reversed')"
	if f.Provider != "" {
		args = append(args, f.Provider)
		where += " and p.rail = $" + itoa(len(args))
	}
	if cur != nil {
		args = append(args, cur.At, cur.ID)
		where += " and (p.created_at, p.id) < ($" + itoa(len(args)-1) + ", $" + itoa(len(args)) + "::uuid)"
	}
	rows, err := r.Pool.Query(ctx, `
		select p.id::text, p.rail, p.user_id::text, pr.display_name, p.product_id, p.diamonds, p.price_paise, p.state,
		       p.order_id, g.order_id, g.channel, ar.status, p.credit_entry_id::text, p.reversed_diamonds, p.created_at, p.verified_at
		  from commerce.purchases p
		  left join identity.profiles pr on pr.user_id = p.user_id
		  left join commerce.gateway_orders g on g.purchase_id = p.id
		  left join commerce.play_alt_billing_reports ar on ar.order_id = g.order_id and ar.kind = 'transaction'
		 `+where+` order by p.created_at desc, p.id desc limit $1`, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var out []purchases.AdminCreditRow
	for rows.Next() {
		var c purchases.AdminCreditRow
		if err := rows.Scan(&c.PurchaseId, &c.Provider, &c.UserId, &c.DisplayName, &c.ProductId, &c.Diamonds, &c.PricePaise, &c.State,
			&c.ProviderOrderId, &c.OrderId, &c.Channel, &c.ReportStatus, &c.LedgerEntryId, &c.ReversedDiamonds, &c.CreatedAt, &c.VerifiedAt); err != nil {
			return nil, "", err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > f.Limit {
		out = out[:f.Limit]
		last := out[len(out)-1]
		next = EncodeCursor(last.CreatedAt, last.PurchaseId)
	}
	return out, next, nil
}
