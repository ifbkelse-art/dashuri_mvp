package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"dashuri/backend/internal/modules/admin"
)

// AdminFinanceRepo implements admin.FinanceRepository.
type AdminFinanceRepo struct {
	Pool *pgxpool.Pool
}

var _ admin.FinanceRepository = AdminFinanceRepo{}

func (r AdminFinanceRepo) FinanceTotals(ctx context.Context, from, to time.Time) (map[string]any, error) {
	var ordersCreated, ordersCredited, ordersFailed, ordersExpired, gross, diamonds, fees, feeTax int64
	if err := r.Pool.QueryRow(ctx, `
		select count(*),
		       count(*) filter (where o.state = 'credited'),
		       count(*) filter (where o.state = 'failed'),
		       count(*) filter (where o.state = 'expired'),
		       coalesce(sum(o.amount_paise) filter (where o.state = 'credited'), 0),
		       coalesce(sum(o.diamonds) filter (where o.state = 'credited'), 0),
		       coalesce(sum(p.fee_paise) filter (where o.state = 'credited'), 0),
		       coalesce(sum(p.tax_paise) filter (where o.state = 'credited'), 0)
		  from commerce.gateway_orders o
		  left join commerce.gateway_payments p on p.provider_payment_id = o.paid_payment_id
		 where o.created_at >= $1 and o.created_at < $2`, from, to).
		Scan(&ordersCreated, &ordersCredited, &ordersFailed, &ordersExpired, &gross, &diamonds, &fees, &feeTax); err != nil {
		return nil, err
	}
	var refundsN, refundsPaise, disputesOpen int64
	if err := r.Pool.QueryRow(ctx, `
		select count(*), coalesce(sum(amount_paise), 0) from commerce.gateway_refunds
		 where status = 'processed' and coalesce(processed_at, created_at) >= $1 and coalesce(processed_at, created_at) < $2`, from, to).
		Scan(&refundsN, &refundsPaise); err != nil {
		return nil, err
	}
	if err := r.Pool.QueryRow(ctx, `select count(*) from commerce.gateway_orders where dispute_state = 'open'`).Scan(&disputesOpen); err != nil {
		return nil, err
	}
	var paidN, paidPaise, payoutFees, payoutTax, reviewN, reviewPaise, attentionN, processingN int64
	if err := r.Pool.QueryRow(ctx, `
		select count(*) filter (where status = 'processed'), coalesce(sum(amount_paise) filter (where status = 'processed'), 0),
		       coalesce(sum(fees_paise), 0), coalesce(sum(tax_paise), 0)
		  from payouts.payout_attempts where coalesce(settled_at, updated_at) >= $1 and coalesce(settled_at, updated_at) < $2`, from, to).
		Scan(&paidN, &paidPaise, &payoutFees, &payoutTax); err != nil {
		return nil, err
	}
	if err := r.Pool.QueryRow(ctx, `
		select count(*) filter (where status = 'requested'), coalesce(sum(amount_paise) filter (where status = 'requested'), 0),
		       count(*) filter (where status = 'attention'), count(*) filter (where status = 'processing')
		  from payouts.withdrawals`).Scan(&reviewN, &reviewPaise, &attentionN, &processingN); err != nil {
		return nil, err
	}
	var playN, playPaise, altN, altPaise, webN, webPaise int64
	if err := r.Pool.QueryRow(ctx, `
		select count(*) filter (where p.rail = 'google_play'), coalesce(sum(p.price_paise) filter (where p.rail = 'google_play'), 0),
		       count(*) filter (where g.channel = 'play_user_choice'), coalesce(sum(p.price_paise) filter (where g.channel = 'play_user_choice'), 0),
		       count(*) filter (where p.rail = 'razorpay' and g.channel = 'web'), coalesce(sum(p.price_paise) filter (where p.rail = 'razorpay' and g.channel = 'web'), 0)
		  from commerce.purchases p left join commerce.gateway_orders g on g.purchase_id = p.id
		 where p.state in ('credited', 'reversed') and p.created_at >= $1 and p.created_at < $2`, from, to).
		Scan(&playN, &playPaise, &altN, &altPaise, &webN, &webPaise); err != nil {
		return nil, err
	}
	var repPending, repOverdue, repFailed, repReported int64
	if err := r.Pool.QueryRow(ctx, `
		select count(*) filter (where status in ('pending', 'retrying')),
		       count(*) filter (where status in ('pending', 'retrying') and due_at < now()),
		       count(*) filter (where status = 'failed'),
		       count(*) filter (where status = 'reported' and created_at >= $1 and created_at < $2)
		  from commerce.play_alt_billing_reports`, from, to).Scan(&repPending, &repOverdue, &repFailed, &repReported); err != nil {
		return nil, err
	}
	var openFindings, webhookErrors, pendingMethods int64
	if err := r.Pool.QueryRow(ctx, `select count(*) from finance.reconciliation_items where resolved_at is null`).Scan(&openFindings); err != nil {
		return nil, err
	}
	if err := r.Pool.QueryRow(ctx, `select count(*) from finance.webhook_events where outcome = 'error'`).Scan(&webhookErrors); err != nil {
		return nil, err
	}
	if err := r.Pool.QueryRow(ctx, `select count(*) from payouts.beneficiaries where method is not null and name_review = 'pending' and status = 'active'`).
		Scan(&pendingMethods); err != nil {
		return nil, err
	}
	return map[string]any{
		"orders_created": ordersCreated, "orders_credited": ordersCredited, "orders_failed": ordersFailed, "orders_expired": ordersExpired,
		"gross_collected_paise": gross, "diamonds_credited": diamonds, "gateway_fees_paise": fees, "gateway_fee_tax_paise": feeTax,
		"net_of_fees_paise": gross - fees, "refunds_processed": refundsN, "refunds_processed_paise": refundsPaise,
		"disputes_open":     disputesOpen,
		"payouts_processed": paidN, "payouts_processed_paise": paidPaise, "payout_fees_paise": payoutFees, "payout_fee_tax_paise": payoutTax,
		"withdrawals_awaiting_review": reviewN, "withdrawals_awaiting_review_paise": reviewPaise,
		"withdrawals_needing_attention": attentionN, "withdrawals_processing": processingN,
		"payout_methods_awaiting_review": pendingMethods,
		"reconciliation_open_findings":   openFindings, "webhook_errors": webhookErrors,
		"google_play_purchases": playN, "google_play_purchases_paise": playPaise,
		"razorpay_user_choice_purchases": altN, "razorpay_user_choice_purchases_paise": altPaise,
		"razorpay_web_purchases": webN, "razorpay_web_purchases_paise": webPaise,
		"play_reports_pending": repPending, "play_reports_overdue": repOverdue, "play_reports_failed": repFailed,
		"play_reports_reported": repReported,
	}, nil
}

func (r AdminFinanceRepo) LastReconRuns(ctx context.Context) ([]admin.ReconRun, error) {
	rows, err := r.Pool.Query(ctx, `
		select distinct on (kind) id::text, kind, started_at, finished_at, status, checked, discrepancies, summary, error
		  from finance.reconciliation_runs order by kind, started_at desc`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []admin.ReconRun
	for rows.Next() {
		var x admin.ReconRun
		var raw []byte
		if err := rows.Scan(&x.Id, &x.Kind, &x.StartedAt, &x.FinishedAt, &x.Status, &x.Checked, &x.Discrepancies, &raw, &x.Error); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(raw, &x.Summary)
		out = append(out, x)
	}
	return out, rows.Err()
}

func (r AdminFinanceRepo) ReconFindings(ctx context.Context, open bool, limit int) ([]admin.ReconFinding, error) {
	cond := "resolved_at is null"
	if !open {
		cond = "resolved_at is not null"
	}
	rows, err := r.Pool.Query(ctx, `
		select id, run_id::text, kind, provider, reference, details, created_at, resolved_at, resolved_by::text, resolution
		  from finance.reconciliation_items where `+cond+` order by id desc limit $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []admin.ReconFinding
	for rows.Next() {
		var x admin.ReconFinding
		var raw []byte
		if err := rows.Scan(&x.Id, &x.RunId, &x.Kind, &x.Provider, &x.Reference, &raw, &x.CreatedAt, &x.ResolvedAt, &x.ResolvedBy, &x.Resolution); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(raw, &x.Details)
		out = append(out, x)
	}
	return out, rows.Err()
}

func (r AdminFinanceRepo) ResolveFinding(ctx context.Context, id int64, by, resolution string) error {
	err := FinanceStore{Pool: r.Pool}.ResolveReconItem(ctx, id, by, resolution)
	if errors.Is(err, ErrReconItemNotOpen) {
		return admin.ErrFindingNotOpen
	}
	return err
}

func (r AdminFinanceRepo) WebhookEvents(ctx context.Context, provider, outcome string, limit int) ([]admin.WebhookEvent, error) {
	args := []any{limit}
	where := "where true"
	if provider != "" {
		args = append(args, provider)
		where += " and provider = $" + itoa(len(args))
	}
	switch outcome {
	case "":
	case "pending":
		where += " and outcome is null"
	default:
		args = append(args, outcome)
		where += " and outcome = $" + itoa(len(args))
	}
	rows, err := r.Pool.Query(ctx, `
		select id, provider, event_id, event_type, entity_id, received_at, processed_at, outcome, error, attempts
		  from finance.webhook_events `+where+` order by id desc limit $1`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []admin.WebhookEvent
	for rows.Next() {
		var x admin.WebhookEvent
		if err := rows.Scan(&x.Id, &x.Provider, &x.EventId, &x.EventType, &x.EntityId, &x.ReceivedAt, &x.ProcessedAt, &x.Outcome, &x.Error, &x.Attempts); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// FinanceAudit lists money-related audit events only.
func (r AdminFinanceRepo) FinanceAudit(ctx context.Context, limit int) ([]admin.AuditItem, error) {
	rows, err := r.Pool.Query(ctx, `
		select e.at, e.actor, coalesce(ap.display_name, sm.name), e.action, e.target, coalesce(tp.display_name, tm.name),
		       nullif(coalesce(e.details->>'reason', e.details->>'note', e.details->>'resolution'), '')
		  from audit.events e
		  left join identity.profiles ap on ap.user_id::text = e.actor
		  left join identity.profiles tp on tp.user_id::text = e.target
		  -- Staff accounts have no app profile: use the staff member's name.
		  left join staff.members sm on sm.id::text = e.actor
		  left join staff.members tm on tm.id::text = e.target
		 where e.action like 'gateway.%' or e.action like 'purchase.%' or e.action like 'payouts.%'
		    or e.action like 'finance.%' or e.action like 'ledger.%' or e.action like 'cashfree.%'
		 order by e.id desc limit $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []admin.AuditItem
	for rows.Next() {
		var a admin.AuditItem
		if err := rows.Scan(&a.At, &a.Actor, &a.ActorName, &a.Action, &a.Target, &a.TargetName, &a.Reason); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
