package purchases

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"dashuri/backend/internal/platform/apperr"
	"dashuri/backend/internal/platform/auth"
)

// Gateway order channels.
const (
	ChannelWeb            = "web"
	ChannelPlayUserChoice = "play_user_choice"
)

// ErrTokenUsed: the Play externalTransactionToken is already on another order.
var ErrTokenUsed = errors.New("purchases: external transaction token already used")

// ReportDeadline is Google's limit for reporting an alternative billing
// transaction after the payment is authorized.
const ReportDeadline = 24 * time.Hour

// SplitTax splits a GST-inclusive amount (paise) into pre-tax and tax at
// taxBPS basis points. Pre-tax is rounded to the nearest paisa and tax is
// the remainder, so pre-tax + tax always equals the amount paid.
func SplitTax(grossPaise, taxBPS int64) (preTax, tax int64) {
	preTax = (grossPaise*10000*2 + (10000 + taxBPS)) / ((10000 + taxBPS) * 2)
	return preTax, grossPaise - preTax
}

// paiseToMicros: Google's Price.priceMicros is a decimal string, 10^6 per rupee.
func paiseToMicros(paise int64) string { return strconv.FormatInt(paise*10000, 10) }

func (s *Service) transactionReport(rec GatewayOrderRecord, pay GatewayPayment, now time.Time) (AltBillingReport, error) {
	if s.deps.AltTaxBPS <= 0 {
		return AltBillingReport{}, fmt.Errorf("alternative billing tax rate is not configured")
	}
	authorized := pay.CreatedAt
	if authorized.IsZero() || authorized.After(now) {
		authorized = now
	}
	preTax, tax := SplitTax(rec.AmountPaise, s.deps.AltTaxBPS)
	body := ExternalTransactionBody{
		OriginalPreTaxAmount: Price{PriceMicros: paiseToMicros(preTax), Currency: rec.Currency},
		OriginalTaxAmount:    Price{PriceMicros: paiseToMicros(tax), Currency: rec.Currency},
		TransactionTime:      authorized.UTC().Format(time.RFC3339),
		OneTimeTransaction:   &OneTimeExternalTransaction{ExternalTransactionToken: rec.PlayToken},
		UserTaxAddress:       ExternalTransactionAddress{RegionCode: "IN", AdministrativeArea: rec.BillingState},
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return AltBillingReport{}, err
	}
	return AltBillingReport{OrderID: rec.OrderID, Kind: "transaction", ExternalTransactionID: rec.OrderID,
		Status: ReportPending, Request: raw, DueAt: authorized.Add(ReportDeadline), NextAttemptAt: now}, nil
}

// enqueueRefundReport queues externalTransactions.refund for a processed
// refund (or lost chargeback) of a user-choice order. A refund of the whole
// amount is a fullRefund; anything else is a partialRefund with its pre-tax
// part. Queued once per refund id.
func (s *Service) enqueueRefundReport(ctx context.Context, rec GatewayOrderRecord, refundID string, paise int64) error {
	now := s.deps.Clock.Now()
	body := ExternalRefundBody{RefundTime: now.UTC().Format(time.RFC3339)}
	if paise >= rec.AmountPaise {
		body.FullRefund = &struct{}{}
	} else {
		preTax, _ := SplitTax(paise, s.deps.AltTaxBPS)
		body.PartialRefund = &PartialRefund{RefundID: refundID, RefundPreTaxAmount: Price{PriceMicros: paiseToMicros(preTax), Currency: rec.Currency}}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return s.deps.Repo.EnqueueAltBillingReport(ctx, AltBillingReport{OrderID: rec.OrderID, Kind: "refund", RefundID: refundID,
		ExternalTransactionID: rec.OrderID, Status: ReportPending, Request: raw, DueAt: now.Add(ReportDeadline), NextAttemptAt: now})
}

// reportSoon sends whatever is due right now, best effort.
func (s *Service) reportSoon(ctx context.Context) {
	if s.deps.AltBilling == nil {
		return
	}
	if _, err := s.ReportAltBilling(ctx, 5); err != nil {
		slog.WarnContext(ctx, "alternative billing report deferred to the job", "err", err)
	}
}

// retryDelay: 1, 2, 4 … minutes, capped at 30, so a short Google outage is
// absorbed well inside the 24-hour deadline.
func retryDelay(attempt int) time.Duration {
	d := time.Minute << min(attempt, 5)
	return min(d, 30*time.Minute)
}

// ReportAltBilling is the `report-play-alternative-billing` job: sends due
// reports to Google Play, one row lock at a time. Returns how many were
// reported. Overdue reports are logged and surface in the finance console.
func (s *Service) ReportAltBilling(ctx context.Context, max int) (int, error) {
	if s.deps.Repo == nil {
		return 0, errDB
	}
	if s.deps.AltBilling == nil || s.deps.PackageName == "" {
		return 0, apperr.Unavailable("alt_billing_reporting_not_configured", "Google Play reporting credentials are not configured")
	}
	reported := 0
	for i := 0; i < max; i++ {
		found, err := s.deps.Repo.ClaimDueAltBillingReport(ctx, s.deps.Clock.Now(), func(r AltBillingReport) AltBillingOutcome {
			out := s.sendReport(ctx, r)
			if out.Status == ReportReported {
				reported++
			}
			return out
		})
		if err != nil {
			return reported, err
		}
		if !found {
			break
		}
	}
	return reported, nil
}

func (s *Service) sendReport(ctx context.Context, r AltBillingReport) AltBillingOutcome {
	now := s.deps.Clock.Now()
	retry := func(err error) AltBillingOutcome {
		if now.After(r.DueAt) {
			slog.ErrorContext(ctx, "alternative billing report OVERDUE", "order_id", r.OrderID, "kind", r.Kind, "err", err)
		}
		return AltBillingOutcome{Status: ReportRetrying, HTTPError: err.Error(), NextAttemptAt: now.Add(retryDelay(r.Attempts))}
	}
	ok := func(res ExternalTransactionResult) AltBillingOutcome {
		return AltBillingOutcome{Status: ReportReported, Response: res.Raw, TransactionState: res.TransactionState}
	}
	pkg := s.deps.PackageName
	switch r.Kind {
	case "transaction":
		var body ExternalTransactionBody
		if err := json.Unmarshal(r.Request, &body); err != nil {
			return AltBillingOutcome{Status: ReportFailed, HTTPError: "stored request unreadable: " + err.Error()}
		}
		res, err := s.deps.AltBilling.CreateExternalTransaction(ctx, pkg, r.ExternalTransactionID, body)
		switch {
		case err == nil:
			return ok(res)
		case errors.Is(err, ErrExternalTxExists):
			// A previous attempt reached Google but its answer was lost.
			got, gerr := s.deps.AltBilling.GetExternalTransaction(ctx, pkg, r.ExternalTransactionID)
			if gerr != nil {
				return retry(gerr)
			}
			return ok(got)
		case errors.Is(err, ErrExternalTxRejected):
			return AltBillingOutcome{Status: ReportFailed, HTTPError: err.Error()}
		}
		return retry(err)
	case "refund":
		done, err := s.deps.Repo.AltTransactionReported(ctx, r.OrderID)
		if err != nil {
			return retry(err)
		}
		if !done {
			// Google must know the transaction before a refund can be reported.
			return AltBillingOutcome{Status: ReportRetrying, HTTPError: "waiting for the transaction report", NextAttemptAt: now.Add(retryDelay(r.Attempts))}
		}
		var body ExternalRefundBody
		if err := json.Unmarshal(r.Request, &body); err != nil {
			return AltBillingOutcome{Status: ReportFailed, HTTPError: "stored request unreadable: " + err.Error()}
		}
		res, err := s.deps.AltBilling.RefundExternalTransaction(ctx, pkg, r.ExternalTransactionID, body)
		switch {
		case err == nil:
			return ok(res)
		case errors.Is(err, ErrExternalTxRejected):
			// e.g. the same partial refund id twice ("subsequent refunds with the
			// same id will fail"), or a full refund already applied: check Google.
			got, gerr := s.deps.AltBilling.GetExternalTransaction(ctx, pkg, r.ExternalTransactionID)
			if gerr == nil && got.TransactionState == "TRANSACTION_CANCELED" && body.FullRefund != nil {
				return ok(got)
			}
			return AltBillingOutcome{Status: ReportFailed, HTTPError: err.Error()}
		}
		return retry(err)
	}
	return AltBillingOutcome{Status: ReportFailed, HTTPError: "unknown report kind " + r.Kind}
}

// RetryAltBillingReport: POST /v1/admin/finance/play-reports/{id}/retry
// (finance). Moves a failed report back into the queue after a person fixed
// the cause (e.g. Play Console permission, enrollment).
func (s *Service) RetryAltBillingReport(ctx context.Context, staff auth.Principal, id, note string) error {
	if s.deps.Repo == nil {
		return errDB
	}
	if _, ok, err := s.deps.Repo.AltBillingReport(ctx, id); err != nil {
		return apperr.Internal(err)
	} else if !ok {
		return apperr.NotFound("report")
	}
	if err := s.deps.Repo.RetryAltBillingReport(ctx, id, staff.UserID, note); err != nil {
		if errors.Is(err, ErrReportNotFailed) {
			return apperr.Conflict("report_not_failed", "only a failed report can be retried by hand")
		}
		return apperr.Internal(err)
	}
	s.reportSoon(ctx)
	return nil
}

// ErrReportNotFailed: a manual retry of a report that is not failed.
var ErrReportNotFailed = errors.New("purchases: report is not failed")
