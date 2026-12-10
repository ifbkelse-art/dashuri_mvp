package payouts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"dashuri/backend/internal/platform/apperr"
)

func hashHex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// ---------------------------------------------------------------- read models

type AdminWithdrawalFilter struct {
	Status string // "" (all), requested, processing, attention, paid, failed, rejected, cancelled
	HostID string
	Cursor string
	Limit  int
}

type AdminWithdrawalRow struct {
	Id              string     `json:"id"`
	HostId          string     `json:"host_id"`
	HostName        *string    `json:"host_name"`
	Beans           int64      `json:"beans"`
	AmountPaise     int64      `json:"amount_paise"`
	TdsPaise        int64      `json:"tds_paise"`
	FeePaise        int64      `json:"fee_paise"`
	Status          string     `json:"status"`
	RequestedAt     time.Time  `json:"requested_at"`
	ReviewedBy      *string    `json:"reviewed_by"`
	ReviewedAt      *time.Time `json:"reviewed_at"`
	ReviewNote      *string    `json:"review_note"`
	PaidAt          *time.Time `json:"paid_at"`
	Method          *string    `json:"method"`
	AccountLast4    *string    `json:"account_last4"`
	VPA             *string    `json:"vpa"`
	PayoutVerified  bool       `json:"payout_verified"`
	KycState        *string    `json:"kyc_state"`
	Verification    *string    `json:"verification_status"`
	HostState       *string    `json:"host_state"`
	AccountStatus   *string    `json:"account_status"`
	LastAttemptStat *string    `json:"last_attempt_status"`
	LastFailure     *string    `json:"last_failure"`
}

type AdminAttempt struct {
	Id       string `json:"id"`
	Provider string `json:"provider"`
	// PayTo is the UPI id or bank account number finance must pay, and
	// PayToIFSC the bank's IFSC (manual payouts only).
	PayTo            *string    `json:"pay_to,omitempty"`
	PayToIFSC        *string    `json:"pay_to_ifsc,omitempty"`
	FundAccountID    string     `json:"-"`
	ProviderPayoutId *string    `json:"provider_payout_id"`
	Status           string     `json:"status"`
	Mode             string     `json:"mode"`
	AmountPaise      int64      `json:"amount_paise"`
	FeesPaise        *int64     `json:"fees_paise"`
	TaxPaise         *int64     `json:"tax_paise"`
	UTR              *string    `json:"utr"`
	FailureReason    *string    `json:"failure_reason"`
	InitiatedBy      *string    `json:"initiated_by"`
	CreatedAt        time.Time  `json:"created_at"`
	SettledAt        *time.Time `json:"settled_at"`
}

type AdminAuditEvent struct {
	At      time.Time      `json:"at"`
	Actor   string         `json:"actor"`
	Action  string         `json:"action"`
	Target  *string        `json:"target"`
	Details map[string]any `json:"details"`
}

type AdminWithdrawalDetail struct {
	Withdrawal AdminWithdrawalRow `json:"withdrawal"`
	Attempts   []AdminAttempt     `json:"attempts"`
	Audit      []AdminAuditEvent  `json:"audit"`
	// Ledger balances of the host (Beans), for the reviewer.
	BeansAvailable     int64 `json:"beans_available"`
	BeansPayoutPending int64 `json:"beans_payout_pending"`
}

type AdminBeneficiaryFilter struct {
	Status string // "" | pending_review | verified | failed
	HostID string
	Cursor string
	Limit  int
}

type AdminBeneficiaryRow struct {
	HostId           string     `json:"host_id"`
	HostName         *string    `json:"host_name"`
	KycState         *string    `json:"kyc_state"`
	Method           *string    `json:"method"`
	HolderName       *string    `json:"holder_name"`
	AccountLast4     *string    `json:"account_last4"`
	IFSC             *string    `json:"ifsc"`
	VPA              *string    `json:"vpa"`
	ValidationStatus string     `json:"validation_status"`
	AccountStatus    *string    `json:"account_status"`
	RegisteredName   *string    `json:"registered_name"`
	NameReview       string     `json:"name_review"`
	Verified         bool       `json:"verified"`
	Status           string     `json:"status"`
	ReviewedBy       *string    `json:"reviewed_by"`
	ReviewedAt       *time.Time `json:"reviewed_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

// AdminReadModel backs the finance payout views.
type AdminReadModel interface {
	AdminWithdrawals(ctx context.Context, f AdminWithdrawalFilter) ([]AdminWithdrawalRow, string, error)
	AdminWithdrawalDetail(ctx context.Context, id string) (AdminWithdrawalDetail, bool, error)
	AdminBeneficiaries(ctx context.Context, f AdminBeneficiaryFilter) ([]AdminBeneficiaryRow, string, error)
}

func page[T any](items []T, next string, err error) (Page[T], error) {
	if errors.Is(err, ErrBadCursor) {
		return Page[T]{}, apperr.Validation(map[string]string{"cursor": "invalid"})
	}
	if err != nil {
		return Page[T]{}, apperr.Internal(err)
	}
	if items == nil {
		items = []T{}
	}
	out := Page[T]{Items: items}
	if next != "" {
		out.NextCursor = &next
	}
	return out, nil
}

// AdminListWithdrawals: GET /v1/admin/finance/withdrawals.
func (s *Service) AdminListWithdrawals(ctx context.Context, f AdminWithdrawalFilter) (Page[AdminWithdrawalRow], error) {
	if s.deps.Repo == nil {
		return Page[AdminWithdrawalRow]{}, errDB
	}
	switch f.Status {
	case "", WRequested, WProcessing, WAttention, WPaid, WFailed, WRejected, WCancelled:
	default:
		return Page[AdminWithdrawalRow]{}, apperr.Validation(map[string]string{"status": "unknown"})
	}
	return page(s.deps.Repo.AdminWithdrawals(ctx, f))
}

// AdminWithdrawalDetail: GET /v1/admin/finance/withdrawals/{id}.
func (s *Service) AdminWithdrawalDetail(ctx context.Context, id string) (AdminWithdrawalDetail, error) {
	if s.deps.Repo == nil {
		return AdminWithdrawalDetail{}, errDB
	}
	d, ok, err := s.deps.Repo.AdminWithdrawalDetail(ctx, id)
	if err != nil {
		return d, apperr.Internal(err)
	}
	if !ok {
		return d, apperr.NotFound("withdrawal")
	}
	if hp, ok := s.deps.Provider.(HandPaid); ok {
		for i := range d.Attempts {
			at := &d.Attempts[i]
			if at.Provider != ManualProvider {
				continue
			}
			payTo, ifsc, ok := hp.Destination(at.FundAccountID)
			if !ok {
				slog.ErrorContext(ctx, "manual payout destination cannot be read", "attempt_id", at.Id)
				continue
			}
			at.PayTo = &payTo
			if ifsc != "" {
				at.PayToIFSC = &ifsc
			}
		}
	}
	return d, nil
}

// AdminListBeneficiaries: GET /v1/admin/finance/beneficiaries.
func (s *Service) AdminListBeneficiaries(ctx context.Context, f AdminBeneficiaryFilter) (Page[AdminBeneficiaryRow], error) {
	if s.deps.Repo == nil {
		return Page[AdminBeneficiaryRow]{}, errDB
	}
	switch f.Status {
	case "", "pending_review", "verified", "failed":
	default:
		return Page[AdminBeneficiaryRow]{}, apperr.Validation(map[string]string{"status": "unknown"})
	}
	return page(s.deps.Repo.AdminBeneficiaries(ctx, f))
}

// ---------------------------------------------------------------- reconciliation

// ReconStore records runs (finance.reconciliation_*) and checks payout
// invariants in the database.
type ReconStore interface {
	StartReconRun(ctx context.Context, kind string, from, to time.Time) (string, error)
	AddReconItem(ctx context.Context, runID, kind, provider, reference string, details map[string]any) (bool, error)
	FinishReconRun(ctx context.Context, runID, status string, checked, discrepancies int, summary map[string]any, errText string) error
	// PendingBalanceMismatches: hosts whose bean_payout_pending balance is not
	// the sum of their open withdrawals (requested/processing/attention).
	PendingBalanceMismatches(ctx context.Context) ([]PendingMismatch, error)
	// PaidWithoutEntry: paid withdrawals with no processed attempt carrying a
	// payout_paid entry.
	PaidWithoutEntry(ctx context.Context) ([]string, error)
	// AttemptsUpdatedBetween lists attempts touched in the window (any status).
	AttemptsUpdatedBetween(ctx context.Context, from, to time.Time, limit int) ([]AttemptRecord, error)
	PayoutTotals(ctx context.Context, from, to time.Time) (map[string]any, error)
}

type PendingMismatch struct {
	HostID      string
	Ledger      int64
	Withdrawals int64
}

// Payout reconciliation finding kinds.
const (
	ReconStatusMismatch   = "payout_status_mismatch"   // provider status differs after a re-sync
	ReconPendingMismatch  = "pending_balance_mismatch" // ledger reservation ≠ open withdrawals
	ReconPaidWithoutEntry = "paid_without_ledger_entry"
	ReconStuckCreating    = "payout_stuck_creating" // no provider record > 1 h after creation
	ReconAmountMismatch   = "payout_amount_mismatch"
)

type ReconReport struct {
	RunID         string `json:"run_id"`
	Checked       int    `json:"checked"`
	Discrepancies int    `json:"discrepancies"`
	// NewFindings counts findings recorded for the first time in this run
	// (an open finding is not recorded again).
	NewFindings int            `json:"new_findings"`
	Summary     map[string]any `json:"summary"`
}

// ReconcilePayouts compares attempts touched in [from, to) with the provider
// (re-syncing each, which repairs a missed webhook), and checks the ledger
// invariants for every host.
func (s *Service) ReconcilePayouts(ctx context.Context, from, to time.Time) (ReconReport, error) {
	if err := s.ready(); err != nil {
		return ReconReport{}, err
	}
	prov := s.deps.Provider.Name()
	runID, err := s.deps.Repo.StartReconRun(ctx, "payouts", from, to)
	if err != nil {
		return ReconReport{}, err
	}
	rep := ReconReport{RunID: runID, Summary: map[string]any{}}
	add := func(kind, ref string, d map[string]any) {
		rep.Discrepancies++
		if created, err := s.deps.Repo.AddReconItem(ctx, runID, kind, prov, ref, d); err != nil {
			slog.ErrorContext(ctx, "recon item write failed", "kind", kind, "err", err)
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
		if err := s.deps.Repo.FinishReconRun(ctx, runID, status, rep.Checked, rep.Discrepancies, rep.Summary, errText); err != nil {
			return rep, err
		}
		return rep, runErr
	}

	attempts, err := s.deps.Repo.AttemptsUpdatedBetween(ctx, from, to, 5000)
	if err != nil {
		return finish(err)
	}
	now := s.deps.Clock.Now()
	for _, at := range attempts {
		rep.Checked++
		if at.ProviderPayoutID == "" {
			if at.Status == AttemptCreating && now.Sub(at.CreatedAt) > time.Hour {
				if err := s.syncAttempt(ctx, at, "system:reconcile-payouts"); err != nil {
					slog.WarnContext(ctx, "recon payout sync failed", "attempt_id", at.ID, "err", err)
				}
				if cur, ok, _ := s.deps.Repo.Attempt(ctx, at.ID); ok && cur.ProviderPayoutID == "" {
					add(ReconStuckCreating, at.ID, map[string]any{"withdrawal_id": at.WithdrawalID})
				}
			}
			continue
		}
		pp, err := s.deps.Provider.Payout(ctx, at.ProviderPayoutID)
		if err != nil {
			slog.WarnContext(ctx, "recon payout fetch failed", "attempt_id", at.ID, "err", err)
			continue
		}
		if pp.AmountPaise != 0 && pp.AmountPaise != at.AmountPaise {
			add(ReconAmountMismatch, at.ID, map[string]any{"ours": at.AmountPaise, "provider": pp.AmountPaise})
			continue
		}
		if pp.Status != at.Status {
			if _, err := s.apply(ctx, at.ID, pp, "system:reconcile-payouts"); err != nil {
				add(ReconStatusMismatch, at.ID, map[string]any{"ours": at.Status, "provider": pp.Status, "error": err.Error()})
				continue
			}
			if cur, ok, _ := s.deps.Repo.Attempt(ctx, at.ID); ok && cur.Status != pp.Status {
				add(ReconStatusMismatch, at.ID, map[string]any{"ours": cur.Status, "provider": pp.Status})
			}
		}
	}
	mism, err := s.deps.Repo.PendingBalanceMismatches(ctx)
	if err != nil {
		return finish(err)
	}
	for _, m := range mism {
		add(ReconPendingMismatch, m.HostID, map[string]any{"ledger_payout_pending": m.Ledger, "open_withdrawals_beans": m.Withdrawals})
	}
	paid, err := s.deps.Repo.PaidWithoutEntry(ctx)
	if err != nil {
		return finish(err)
	}
	for _, id := range paid {
		add(ReconPaidWithoutEntry, id, nil)
	}
	tot, err := s.deps.Repo.PayoutTotals(ctx, from, to)
	if err != nil {
		return finish(fmt.Errorf("totals: %w", err))
	}
	rep.Summary = tot
	return finish(nil)
}
