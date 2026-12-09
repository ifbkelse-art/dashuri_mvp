package payouts

import (
	"context"
	"regexp"
	"strings"

	"dashuri/backend/internal/platform/apperr"
	"dashuri/backend/internal/platform/auth"
)

// ManualProvider is the provider name of hand-made bank transfers
// (adapters/manualpayout): finance pays by UPI from the business account and
// records the UTR here.
const ManualProvider = "manual"

// ManualSettlementRequest is the body of mark-paid / mark-failed.
type ManualSettlementRequest struct {
	UTR    string `json:"utr"`    // mark-paid: the bank's transaction reference
	Reason string `json:"reason"` // mark-failed: why it did not go through
	Note   string `json:"note"`
}

var utrRE = regexp.MustCompile(`^[A-Za-z0-9]{6,35}$`)

func (r *ManualSettlementRequest) validate(paid bool) map[string]string {
	errs := map[string]string{}
	r.UTR, r.Reason, r.Note = strings.TrimSpace(r.UTR), strings.TrimSpace(r.Reason), strings.TrimSpace(r.Note)
	if paid && !utrRE.MatchString(r.UTR) {
		errs["utr"] = "must_be_6_to_35_letters_or_digits"
	}
	if !paid && (len(r.Reason) < 3 || len(r.Reason) > 300) {
		errs["reason"] = "must_be_3_to_300_chars"
	}
	if len(r.Note) > 500 {
		errs["note"] = "too_long"
	}
	return errs
}

func (s *Service) manual() bool {
	return s.deps.Provider != nil && s.deps.Provider.Name() == ManualProvider
}

// MarkPaid: POST /v1/admin/finance/withdrawals/{id}/mark-paid (finance).
// After paying the host from the bank, finance records the UTR; the attempt
// becomes processed and the reserved Beans are settled (ledger), exactly as a
// provider "processed" event would.
func (s *Service) MarkPaid(ctx context.Context, staff auth.Principal, id string, in ManualSettlementRequest) (AdminWithdrawalDetail, error) {
	return s.settleManual(ctx, staff, id, ProviderPayout{Status: PayoutProcessed, UTR: in.UTR}, "payouts.manual_marked_paid", in)
}

// MarkFailed: POST /v1/admin/finance/withdrawals/{id}/mark-failed (finance).
// The transfer did not go through (wrong UPI id, bank failure). The
// withdrawal needs attention: retry (new attempt) or release (Beans return).
func (s *Service) MarkFailed(ctx context.Context, staff auth.Principal, id string, in ManualSettlementRequest) (AdminWithdrawalDetail, error) {
	return s.settleManual(ctx, staff, id, ProviderPayout{Status: PayoutFailed, FailureReason: truncate(in.Reason, 300)}, "payouts.manual_marked_failed", in)
}

func (s *Service) settleManual(ctx context.Context, staff auth.Principal, id string, pp ProviderPayout, action string, in ManualSettlementRequest) (AdminWithdrawalDetail, error) {
	if err := s.ready(); err != nil {
		return AdminWithdrawalDetail{}, err
	}
	if !s.manual() {
		return AdminWithdrawalDetail{}, apperr.BusinessRule("not_manual_payouts", "payouts are sent by the provider, not marked by hand")
	}
	if _, err := s.staffWithdrawal(ctx, staff, id); err != nil {
		return AdminWithdrawalDetail{}, err
	}
	at, ok, err := s.deps.Repo.LiveAttempt(ctx, id)
	if err != nil {
		return AdminWithdrawalDetail{}, apperr.Internal(err)
	}
	if !ok || at.Provider != ManualProvider || IsFinalFailure(at.Status) || at.Status == PayoutProcessed {
		return AdminWithdrawalDetail{}, errWrongState
	}
	if pp.Status == PayoutProcessed {
		// One bank transfer pays one withdrawal: a UTR already recorded on
		// another payout is a typo or a copy-paste, never a second payment.
		used, err := s.deps.Repo.UTRInUse(ctx, pp.UTR, at.ID)
		if err != nil {
			return AdminWithdrawalDetail{}, apperr.Internal(err)
		}
		if used {
			return AdminWithdrawalDetail{}, apperr.Conflict("utr_already_used", "this UTR is already recorded on another payout; check the bank statement")
		}
	}
	pp.ID = at.ProviderPayoutID
	if pp.ID == "" {
		pp.ID = "manual_" + at.ID
	}
	tr, err := s.deps.Repo.ApplyAttempt(ctx, at.ID, pp, "staff:"+staff.UserID, s.deps.Clock.Now())
	if err != nil {
		return AdminWithdrawalDetail{}, apperr.Internal(err)
	}
	if !tr.Changed {
		return AdminWithdrawalDetail{}, errWrongState
	}
	s.audit(ctx, staff.UserID, action, id, map[string]any{"attempt_id": at.ID, "utr": in.UTR, "reason": in.Reason, "note": in.Note})
	s.hint(ctx, tr.Attempt.HostID)
	return s.AdminWithdrawalDetail(ctx, id)
}
