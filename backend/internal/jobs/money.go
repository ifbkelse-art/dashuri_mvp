package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"dashuri/backend/internal/adapters/postgres"
	"dashuri/backend/internal/app"
	"dashuri/backend/internal/modules/purchases"
	"dashuri/backend/internal/platform/apperr"
	"dashuri/backend/internal/platform/healthping"
	"dashuri/backend/internal/wiring"
)

// Money jobs (BE-money). Each is idempotent and bounded.

// ErrLedgerDrift makes `worker reconcile-ledger` exit non-zero.
var ErrLedgerDrift = errors.New("ledger reconciliation found discrepancies")

func init() {
	Register(Job{
		Name: "reconcile-ledger", Schedule: "daily 02:30",
		Doc: "Recompute balances from postings, check entry balance, audit drift (non-zero exit on drift).",
		Run: ReconcileLedger,
	})
	Register(Job{
		Name: "expire-promo-diamonds", Schedule: "daily 01:00",
		Doc: "Expire promotional Diamond grants older than 30 days (PromoExpiry).",
		Run: ExpirePromoDiamonds,
	})
	Register(Job{
		Name: "poll-cashfree-orders", Schedule: "every 10 min",
		Doc: "Re-check open Cashfree orders (<24 h) server-to-server; expire older ones.",
		Run: PollCashfreeOrders,
	})
	Register(Job{
		Name: "poll-voided-purchases", Schedule: "daily 04:00",
		Doc: "Play Voided Purchases API (30 days) → reversal of the unspent amount.",
		Run: PollVoidedPurchases,
	})
	Register(Job{
		Name: "poll-razorpay-orders", Schedule: "every 10 min",
		Doc: "Re-check open Razorpay orders (<24 h) with the provider; credit captured ones once; expire older ones.",
		Run: PollGatewayOrders,
	})
	Register(Job{
		Name: "reconcile-razorpay-payments", Schedule: "daily 03:00",
		Doc: "Compare Razorpay payments (last 3 days) with orders and the ledger; repair missed credits/refunds; record discrepancies.",
		Run: ReconcileGatewayPayments,
	})
	Register(Job{
		Name: "report-play-alternative-billing", Schedule: "every 5 min",
		Doc: "Report Razorpay (user choice billing) transactions and refunds to Google Play; retries with backoff; 24-hour deadline.",
		Run: ReportPlayAlternativeBilling,
	})
	Register(Job{
		Name: "sync-razorpayx-payouts", Schedule: "every 15 min",
		Doc: "Re-read open RazorpayX payout attempts and pending fund-account validations; re-send lost creates with the same idempotency key.",
		Run: SyncPayouts,
	})
	Register(Job{
		Name: "reconcile-payouts", Schedule: "daily 03:30",
		Doc: "Compare payout attempts (last 3 days) with RazorpayX; check reserved Beans equal open withdrawals; record discrepancies.",
		Run: ReconcilePayouts,
	})
}

// ReconcileLedger logs the totals and audits any drift.
func ReconcileLedger(ctx context.Context, env wiring.Env) error {
	rep, err := app.NewAdminService(env).Reconcile(ctx)
	if err != nil {
		return err
	}
	slog.Info("ledger reconciliation", "customer_diamond_liability", rep.CustomerDiamondLiability,
		"promotional_diamond_liability", rep.PromotionalDiamondLiability, "host_bean_liability", rep.HostBeanLiability,
		"host_bean_liability_paise", rep.HostBeanLiabilityPaise, "discrepancies", rep.Discrepancies)
	if rep.Discrepancies == 0 {
		env.Health.Success(ctx, healthping.ReconLedger, "ledger balanced")
		return nil
	}
	env.Health.Fail(ctx, healthping.ReconLedger, fmt.Sprintf("ledger drift: %d discrepancies; see audit ledger.drift_detected", rep.Discrepancies))
	for _, d := range rep.DriftedAccounts {
		slog.Error("ledger drift", "account_id", d.AccountID, "kind", d.Kind, "owner", d.Owner,
			"projected", d.ProjectedValue, "posted", d.PostedValue)
	}
	if err := postgres.InsertAudit(ctx, env.Pool, "system:reconcile-ledger", "ledger.drift_detected", "", map[string]any{
		"drifted_accounts": rep.DriftedAccounts, "unbalanced_entries": rep.UnbalancedEntries}); err != nil {
		return err
	}
	return fmt.Errorf("%w: %d", ErrLedgerDrift, rep.Discrepancies)
}

// ExpirePromoDiamonds is a no-op while no promotional grants exist.
func ExpirePromoDiamonds(ctx context.Context, env wiring.Env) error {
	now := env.Clock.Now()
	grants, expired, users, err := postgres.ExpirePromoGrantsFor(ctx, env.Pool, env.Tx, now.Add(-env.Rules.PromoDiamondTTL), now, 1000)
	// Hint every wallet that changed, even when a later grant failed: those
	// expiries are committed.
	walletsChanged(ctx, env, "promo_expiry", users)
	if err != nil {
		return err
	}
	slog.Info("promo expiry", "grants_processed", grants, "diamonds_expired", expired)
	return nil
}

// walletsChanged sends wallet.updated to each user whose balances a job
// changed, so an open wallet or balance pill re-reads GET /v1/wallet.
// Hints only: failures are logged, never returned.
func walletsChanged(ctx context.Context, env wiring.Env, reason string, users []string) {
	if env.Realtime == nil {
		return
	}
	for _, u := range users {
		if err := env.Realtime.Publish(ctx, "user:"+u, "wallet.updated", map[string]any{"reason": reason}); err != nil {
			slog.WarnContext(ctx, "wallet.updated publish failed", "reason", reason, "err", err)
		}
	}
}

func skipUnavailable(job string, err error) error {
	if e := apperr.As(err); e != nil && e.Kind == apperr.KindUnavailable {
		slog.Warn("job skipped", "job", job, "reason", e.Code)
		return nil
	}
	return err
}

// PollCashfreeOrders re-checks open orders so a lost webhook still credits.
func PollCashfreeOrders(ctx context.Context, env wiring.Env) error {
	checked, expired, err := app.NewPurchasesService(env).PollCashfreeOrders(ctx)
	if err != nil {
		return skipUnavailable("poll-cashfree-orders", err)
	}
	slog.Info("cashfree orders polled", "checked", checked, "expired", expired)
	return nil
}

// PollGatewayOrders re-checks open Razorpay orders so a lost webhook still credits.
func PollGatewayOrders(ctx context.Context, env wiring.Env) error {
	checked, expired, err := app.NewPurchasesService(env).PollGatewayOrders(ctx)
	if err != nil {
		return skipUnavailable("poll-razorpay-orders", err)
	}
	slog.Info("gateway orders polled", "checked", checked, "expired", expired)
	return nil
}

// ReconcileGatewayPayments runs the daily payments reconciliation over the
// last 3 days (overlapping windows are safe: repairs are idempotent and an
// open finding is recorded once).
func ReconcileGatewayPayments(ctx context.Context, env wiring.Env) error {
	to := env.Clock.Now()
	rep, err := app.NewPurchasesService(env).ReconcilePayments(ctx, to.Add(-72*time.Hour), to)
	if err != nil {
		return skipUnavailable("reconcile-razorpay-payments", err)
	}
	logRecon("payments reconciliation", rep.RunID, rep.Checked, rep.Discrepancies, rep.NewFindings)
	pingRecon(ctx, env, healthping.ReconPayments, rep.Checked, rep.Discrepancies, rep.NewFindings)
	return nil
}

// logRecon logs a reconciliation run. NEW findings (for example "captured,
// not credited") are logged at ERROR so the production error alert emails
// the founder; before, they waited silently in the console (audit P1-2).
// A finding that is still open is not recorded again, so it emails once.
func logRecon(msg, runID string, checked, discrepancies, newFindings int) {
	if newFindings > 0 {
		slog.Error(msg+": new findings need review in Dashuri Admin (Finance, Reconciliation)",
			"run_id", runID, "checked", checked, "discrepancies", discrepancies, "new_findings", newFindings)
		return
	}
	slog.Info(msg, "run_id", runID, "checked", checked, "discrepancies", discrepancies)
}

// pingRecon reports a finished reconciliation run to its own external check:
// down when the run found NEW problems, up otherwise (problems already open
// are not new and do not alarm again). A run that did not happen sends
// nothing, so the check goes late and alarms after its grace time.
func pingRecon(ctx context.Context, env wiring.Env, check string, checked, discrepancies, newFindings int) {
	body := fmt.Sprintf("checked %d, discrepancies %d, new findings %d", checked, discrepancies, newFindings)
	if newFindings > 0 {
		env.Health.Fail(ctx, check, body+": review in Dashuri Admin (Finance, Reconciliation)")
		return
	}
	env.Health.Success(ctx, check, body)
}

// SyncPayouts repairs lost payout webhooks and lost create responses.
func SyncPayouts(ctx context.Context, env wiring.Env) error {
	a, v, err := app.NewPayoutsService(env).SyncPayouts(ctx)
	if err != nil {
		return skipUnavailable("sync-razorpayx-payouts", err)
	}
	slog.Info("payouts synced", "attempts", a, "validations", v)
	return nil
}

// ReconcilePayouts runs the daily payout reconciliation over the last 3 days.
func ReconcilePayouts(ctx context.Context, env wiring.Env) error {
	to := env.Clock.Now()
	rep, err := app.NewPayoutsService(env).ReconcilePayouts(ctx, to.Add(-72*time.Hour), to)
	if err != nil {
		return skipUnavailable("reconcile-payouts", err)
	}
	logRecon("payouts reconciliation", rep.RunID, rep.Checked, rep.Discrepancies, rep.NewFindings)
	pingRecon(ctx, env, healthping.ReconPayouts, rep.Checked, rep.Discrepancies, rep.NewFindings)
	return nil
}

// PollVoidedPurchases uses the same reversal path as RTDN.
func PollVoidedPurchases(ctx context.Context, env wiring.Env) error {
	n, err := app.NewPurchasesService(env).PollVoidedPurchases(ctx)
	if errors.Is(err, purchases.ErrPlayNotConfigured) {
		slog.Warn("job skipped", "job", "poll-voided-purchases", "reason", "play_not_configured")
		return nil
	}
	if err != nil {
		return skipUnavailable("poll-voided-purchases", err)
	}
	slog.Info("voided purchases processed", "reversed", n)
	return nil
}

// ReportPlayAlternativeBilling sends due Google Play alternative-billing
// reports (Google's limit is 24 hours after authorization).
func ReportPlayAlternativeBilling(ctx context.Context, env wiring.Env) error {
	n, err := app.NewPurchasesService(env).ReportAltBilling(ctx, 500)
	if err != nil {
		return skipUnavailable("report-play-alternative-billing", err)
	}
	slog.Info("play alternative billing reported", "reported", n)
	return nil
}
