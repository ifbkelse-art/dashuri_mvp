package purchases

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

// ReconRecorder stores reconciliation runs and their findings
// (finance.reconciliation_runs / _items). AddReconItem returns false when the
// same unresolved finding already exists (it is reported once, not daily).
type ReconRecorder interface {
	StartReconRun(ctx context.Context, kind string, from, to time.Time) (string, error)
	AddReconItem(ctx context.Context, runID, kind, provider, reference string, details map[string]any) (bool, error)
	FinishReconRun(ctx context.Context, runID, status string, checked, discrepancies int, summary map[string]any, errText string) error
}

// GatewayLedgerChecker finds credited gateway orders whose ledger credit is
// missing or does not equal the order's Diamonds.
type GatewayLedgerChecker interface {
	GatewayLedgerMismatches(ctx context.Context, from, to time.Time) ([]string, error)
}

// ReconReport summarises one run.
type ReconReport struct {
	RunID         string `json:"run_id"`
	Checked       int    `json:"checked"`
	Discrepancies int    `json:"discrepancies"`
	// NewFindings counts findings recorded for the first time in this run
	// (an open finding is not recorded again).
	NewFindings int            `json:"new_findings"`
	Summary     map[string]any `json:"summary"`
}

// Reconciliation finding kinds (payments).
const (
	ReconUnknownOrderPayment   = "unknown_order_payment"    // captured at provider, order not ours
	ReconCapturedNotCredited   = "captured_not_credited"    // captured at provider, no Diamonds after a re-sync
	ReconDuplicateCapture      = "duplicate_capture"        // more than one captured payment for one order
	ReconCreditedNotCaptured   = "credited_not_captured"    // Diamonds credited, provider does not show the payment captured
	ReconPartialRefund         = "partial_refund_review"    // partial refund: Diamonds not adjusted automatically
	ReconOpenDispute           = "open_dispute"             // chargeback awaiting response
	ReconLedgerMismatch        = "ledger_mismatch"          // credit entry missing or wrong amount
	ReconCreditedWithoutPaymnt = "credited_without_payment" // credited order with no recorded payment id
	ReconAltReportMissing      = "alt_report_missing"       // user-choice order credited without a Google report (re-queued)
	ReconAltReportOverdue      = "alt_report_overdue"       // Google report not done within 24 h
	ReconAltReportFailed       = "alt_report_failed"        // Google rejected the report; a person must act
)

// AltReportChecker lists problem reports for reconciliation.
type AltReportChecker interface {
	ProblemAltReports(ctx context.Context, now time.Time) (overdue, failed []string, err error)
}

// ReconcilePayments compares, for orders and payments created in [from, to):
// the provider's payments, our order and payment tables, and the ledger.
// It repairs what is safe to repair (a missed credit, a missed refund
// reversal: both idempotent) and records everything else for finance.
func (s *Service) ReconcilePayments(ctx context.Context, from, to time.Time) (ReconReport, error) {
	if err := s.gatewayReady(); err != nil {
		return ReconReport{}, err
	}
	rr, ok := s.deps.Repo.(ReconRecorder)
	lc, ok2 := s.deps.Repo.(GatewayLedgerChecker)
	if !ok || !ok2 {
		return ReconReport{}, errDB
	}
	prov := s.provider()
	runID, err := rr.StartReconRun(ctx, "payments", from, to)
	if err != nil {
		return ReconReport{}, err
	}
	rep := ReconReport{RunID: runID, Summary: map[string]any{}}
	add := func(kind, ref string, details map[string]any) {
		rep.Discrepancies++
		if created, err := rr.AddReconItem(ctx, runID, kind, prov, ref, details); err != nil {
			slog.ErrorContext(ctx, "recon item write failed", "kind", kind, "ref", ref, "err", err)
		} else if created {
			rep.NewFindings++
		}
	}
	finish := func(runErr error) (ReconReport, error) {
		status, errText := "ok", ""
		if rep.Discrepancies > 0 {
			status = "discrepancies"
		}
		if runErr != nil {
			status, errText = "error", runErr.Error()
		}
		if err := rr.FinishReconRun(ctx, runID, status, rep.Checked, rep.Discrepancies, rep.Summary, errText); err != nil {
			return rep, err
		}
		return rep, runErr
	}

	// 1. Provider side.
	pays, err := s.deps.Gateway.Payments(ctx, from, to)
	if err != nil {
		return finish(fmt.Errorf("list provider payments: %w", err))
	}
	var capturedN, capturedPaise, feePaise, taxPaise, refundedPaise int64
	byOrder := map[string][]GatewayPayment{}
	seen := map[string]GatewayPayment{}
	for _, p := range pays {
		rep.Checked++
		seen[p.ID] = p
		if paid(p) {
			capturedN++
			capturedPaise += p.AmountPaise
			refundedPaise += p.AmountRefundedPaise
			if p.FeePaise != nil {
				feePaise += *p.FeePaise
			}
			if p.TaxPaise != nil {
				taxPaise += *p.TaxPaise
			}
		}
		if p.OrderID == "" {
			continue // not created through an order (e.g. payment link): not ours to credit
		}
		rec, ok, err := s.deps.Repo.GatewayOrderByProviderID(ctx, p.OrderID)
		if err != nil {
			return finish(err)
		}
		if !ok {
			if paid(p) {
				add(ReconUnknownOrderPayment, p.ID, map[string]any{"provider_order_id": p.OrderID, "amount_paise": p.AmountPaise})
			}
			continue
		}
		if err := s.deps.Repo.UpsertGatewayPayment(ctx, rec.Provider, rec.OrderID, p); err != nil {
			return finish(err)
		}
		byOrder[rec.OrderID] = append(byOrder[rec.OrderID], p)
	}
	rep.Summary["provider_captured_count"] = capturedN
	rep.Summary["provider_captured_paise"] = capturedPaise
	rep.Summary["provider_fee_paise"] = feePaise
	rep.Summary["provider_fee_tax_paise"] = taxPaise
	rep.Summary["provider_refunded_paise"] = refundedPaise

	for orderID, ps := range byOrder {
		rec, _, err := s.deps.Repo.GatewayOrder(ctx, orderID)
		if err != nil {
			return finish(err)
		}
		var captured []GatewayPayment
		var refunded bool
		for _, p := range ps {
			if paid(p) {
				captured = append(captured, p)
			}
			if p.AmountRefundedPaise > 0 {
				refunded = true
			}
		}
		if len(captured) > 1 {
			add(ReconDuplicateCapture, orderID, map[string]any{"captured": len(captured)})
		}
		if len(captured) > 0 && rec.State != OrderCredited {
			if err := s.syncGatewayOrder(ctx, rec); err != nil {
				slog.WarnContext(ctx, "recon re-sync failed", "order_id", orderID, "err", err)
			}
			rec, _, _ = s.deps.Repo.GatewayOrder(ctx, orderID)
			if rec.State != OrderCredited {
				add(ReconCapturedNotCredited, orderID, map[string]any{"state": rec.State, "failure_reason": rec.FailureReason})
			}
		}
		if refunded && rec.PaidPaymentID != "" {
			if err := s.syncRefunds(ctx, rec, rec.PaidPaymentID); err != nil {
				slog.WarnContext(ctx, "recon refund sync failed", "order_id", orderID, "err", err)
			}
			rec, _, _ = s.deps.Repo.GatewayOrder(ctx, orderID)
			if rec.RefundState == "partial" {
				add(ReconPartialRefund, orderID, map[string]any{"refunded_paise": rec.RefundedPaise, "amount_paise": rec.AmountPaise})
			}
		}
	}

	// 2. Our side: every credited order must be backed by a captured payment.
	orders, err := s.deps.Repo.GatewayOrdersBetween(ctx, from, to, 10000)
	if err != nil {
		return finish(err)
	}
	var credited, creditedPaise int64
	for _, o := range orders {
		if o.DisputeState == "open" {
			add(ReconOpenDispute, o.OrderID, map[string]any{"amount_paise": o.AmountPaise})
		}
		if o.State != OrderCredited {
			continue
		}
		credited++
		creditedPaise += o.AmountPaise
		if o.PaidPaymentID == "" {
			add(ReconCreditedWithoutPaymnt, o.OrderID, nil)
			continue
		}
		p, ok := seen[o.PaidPaymentID]
		if !ok {
			if p, err = s.deps.Gateway.Payment(ctx, o.PaidPaymentID); err != nil {
				slog.WarnContext(ctx, "recon payment fetch failed", "order_id", o.OrderID, "err", err)
				continue
			}
		}
		if !paid(p) || p.AmountPaise != o.AmountPaise || p.OrderID != o.ProviderOrderID {
			add(ReconCreditedNotCaptured, o.OrderID, map[string]any{"payment_id": p.ID, "status": p.Status, "amount_paise": p.AmountPaise})
		}
	}
	rep.Summary["orders_credited"] = credited
	rep.Summary["orders_credited_paise"] = creditedPaise

	// 3. Google Play user choice billing reporting.
	missing, err := s.deps.Repo.MissingAltTransactionReports(ctx, from, to)
	if err != nil {
		return finish(err)
	}
	for _, id := range missing {
		// Repair: queue it now (idempotent), and record it.
		rec, ok, err := s.deps.Repo.GatewayOrder(ctx, id)
		if err != nil || !ok {
			continue
		}
		pays, _ := s.deps.Repo.GatewayPayments(ctx, id)
		var pay GatewayPayment
		for _, p := range pays {
			if p.ID == rec.PaidPaymentID {
				pay = p
			}
		}
		if rep, err := s.transactionReport(rec, pay, s.deps.Clock.Now()); err == nil {
			if err := s.deps.Repo.EnqueueAltBillingReport(ctx, rep); err != nil {
				return finish(err)
			}
		}
		add(ReconAltReportMissing, id, nil)
	}
	if ac, ok := s.deps.Repo.(AltReportChecker); ok {
		overdue, failed, err := ac.ProblemAltReports(ctx, s.deps.Clock.Now())
		if err != nil {
			return finish(err)
		}
		for _, id := range overdue {
			add(ReconAltReportOverdue, id, nil)
		}
		for _, id := range failed {
			add(ReconAltReportFailed, id, nil)
		}
	}

	// 4. Ledger side.
	bad, err := lc.GatewayLedgerMismatches(ctx, from, to)
	if err != nil {
		return finish(err)
	}
	for _, id := range bad {
		add(ReconLedgerMismatch, id, nil)
	}
	return finish(nil)
}
