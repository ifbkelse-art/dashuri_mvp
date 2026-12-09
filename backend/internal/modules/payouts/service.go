package payouts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"dashuri/backend/internal/modules/ledger"
	"dashuri/backend/internal/platform/apperr"
	"dashuri/backend/internal/platform/auth"
	"dashuri/backend/internal/platform/clock"
)

// Service implements host payouts:
//
//	Beans ledger → withdrawal request (Beans reserved at once) → eligibility
//	(active Verified Host, verified payout method) → finance review
//	(approve / reject) → provider payout (RazorpayX, idempotent per attempt)
//	→ webhook / poll confirmation → ledger (paid, or reversed / failed and
//	then retried or released) → daily reconciliation.
//
// Economics are unchanged: the withdrawal amount is Rules.PaiseForBeans and
// the minimum is Rules.MinWithdrawalBeans. No TDS or PAN (founder decision 10 Dec 2026). A
// processing fee (Rules.WithdrawalFeeBps, 5%) comes out of the amount: the
// host receives AmountPaise less FeePaise.
type Service struct {
	deps Deps
}

func NewService(d Deps) *Service {
	if d.Clock == nil {
		d.Clock = clock.System{}
	}
	if d.DefaultMode == "" {
		d.DefaultMode = "IMPS"
	}
	if d.MaxMethodChangesPerDay <= 0 {
		d.MaxMethodChangesPerDay = 3
	}
	return &Service{deps: d}
}

var (
	errDB            = apperr.Unavailable("database_unavailable", "database not configured")
	errNotEnabled    = apperr.Unavailable("payouts_not_enabled", "withdrawals are not available yet")
	errNoProvider    = apperr.Unavailable("payouts_not_configured", "the payout provider is not configured on the server")
	errProviderDown  = apperr.Unavailable("payout_provider_unavailable", "the payout provider could not be reached; retry")
	errWrongState    = apperr.Conflict("withdrawal_state", "the withdrawal is not in a state that allows this")
	errOwnWithdrawal = apperr.Forbidden("own_withdrawal", "staff cannot act on their own withdrawal or payout method")
)

func (s *Service) ready() error {
	if !s.deps.Enabled {
		return errNotEnabled
	}
	if s.deps.Repo == nil {
		return errDB
	}
	if s.deps.Provider == nil {
		return errNoProvider
	}
	return nil
}

func (s *Service) audit(ctx context.Context, actor, action, target string, details map[string]any) {
	if err := s.deps.Repo.Audit(ctx, actor, action, target, details); err != nil {
		slog.ErrorContext(ctx, "audit write failed", "action", action, "err", err)
	}
}

func (s *Service) hint(ctx context.Context, hostID string) {
	if s.deps.Events == nil || hostID == "" {
		return
	}
	if err := s.deps.Events.Publish(ctx, "user:"+hostID, "wallet.updated", map[string]any{"reason": "payout"}); err != nil {
		slog.WarnContext(ctx, "wallet.updated publish failed", "err", err)
	}
}

// ---------------------------------------------------------------- payout method

var (
	ifscRE    = regexp.MustCompile(`^[A-Z]{4}0[A-Z0-9]{6}$`)
	accountRE = regexp.MustCompile(`^[0-9]{9,18}$`)
	vpaRE     = regexp.MustCompile(`^[a-zA-Z0-9.\-_]{2,256}@[a-zA-Z]{2,64}$`)
	nameRE    = regexp.MustCompile(`^[A-Za-z][A-Za-z .'\-]{1,99}$`)
)

// MaskVPA keeps the first two characters and the handle: ab****@okaxis.
func MaskVPA(vpa string) string {
	user, handle, ok := strings.Cut(vpa, "@")
	if !ok {
		return "****"
	}
	if len(user) > 2 {
		user = user[:2]
	}
	return user + "****@" + handle
}

func wireMethod(b BeneficiaryRecord) PayoutMethod {
	out := PayoutMethod{Method: b.Method, HolderName: b.HolderName, ValidationStatus: b.ValidationStatus,
		NameReview: b.NameReview, Status: b.Status, Verified: b.NameVerified && b.Status == "active", UpdatedAt: b.UpdatedAt}
	if b.AccountLast4 != "" {
		out.AccountLast4 = &b.AccountLast4
	}
	if b.IFSC != "" {
		out.IFSC = &b.IFSC
	}
	if b.VPAMasked != "" {
		out.VPA = &b.VPAMasked
	}
	if b.ValidationAccountStatus != "" {
		out.AccountStatus = &b.ValidationAccountStatus
	}
	return out
}

// GetPayoutMethod: GET /v1/host/payout-method.
func (s *Service) GetPayoutMethod(ctx context.Context, p auth.Principal) (PayoutMethod, error) {
	if s.deps.Repo == nil {
		return PayoutMethod{}, errDB
	}
	b, ok, err := s.deps.Repo.Beneficiary(ctx, p.UserID)
	if err != nil {
		return PayoutMethod{}, apperr.Internal(err)
	}
	if !ok || b.Method == "" {
		return PayoutMethod{}, apperr.NotFound("payout_method")
	}
	return wireMethod(b), nil
}

// SetPayoutMethod: PUT /v1/host/payout-method. The account number is sent to
// the provider once and never stored (only the last four digits). The method
// is usable after the provider validation completes AND finance approves the
// name on it. No identity check is needed to add one (founder, 7 Dec 2026).
func (s *Service) SetPayoutMethod(ctx context.Context, p auth.Principal, in PayoutMethodRequest) (PayoutMethod, error) {
	if err := s.ready(); err != nil {
		return PayoutMethod{}, err
	}
	if p.Restricted() {
		return PayoutMethod{}, apperr.BusinessRule("account_restricted", "this account is restricted")
	}
	if hp, ok := s.deps.Provider.(HandPaid); ok && in.Method == "bank_account" && !hp.BankAccounts() {
		return PayoutMethod{}, apperr.BusinessRule("upi_only", "payouts go to a UPI id for now; add your UPI id")
	}
	el, err := s.deps.Repo.Eligibility(ctx, p.UserID)
	if err != nil {
		return PayoutMethod{}, apperr.Internal(err)
	}
	if !el.HostApproved {
		return PayoutMethod{}, apperr.BusinessRule("host_not_active", "only active hosts can add a payout method")
	}
	open, err := s.deps.Repo.HasOpenWithdrawal(ctx, p.UserID)
	if err != nil {
		return PayoutMethod{}, apperr.Internal(err)
	}
	if open {
		// Changing the destination while money is in flight is how account
		// takeovers redirect payouts.
		return PayoutMethod{}, apperr.BusinessRule("withdrawal_in_progress", "you can change your payout method after your current withdrawal completes")
	}
	now := s.deps.Clock.Now()
	n, err := s.deps.Repo.CountMethodChangesSince(ctx, p.UserID, now.Add(-24*time.Hour))
	if err != nil {
		return PayoutMethod{}, apperr.Internal(err)
	}
	if n >= s.deps.MaxMethodChangesPerDay {
		return PayoutMethod{}, &apperr.Error{Kind: apperr.KindRateLimited, Code: "too_many_method_changes", Detail: "too many payout method changes today"}
	}
	prev, had, err := s.deps.Repo.Beneficiary(ctx, p.UserID)
	if err != nil {
		return PayoutMethod{}, apperr.Internal(err)
	}
	contactID := ""
	if had && prev.Provider == s.deps.Provider.Name() {
		contactID = prev.ContactID
	}
	if contactID == "" {
		contactID, err = s.deps.Provider.CreateContact(ctx, in.HolderName, p.UserID)
		if err != nil {
			return PayoutMethod{}, s.providerErr(ctx, "create contact", err)
		}
	}
	fa, err := s.deps.Provider.CreateFundAccount(ctx, contactID, PayoutMethodInput{
		Method: in.Method, HolderName: in.HolderName, AccountNumber: in.AccountNumber, IFSC: in.IFSC, VPA: in.VPA})
	if err != nil {
		return PayoutMethod{}, s.providerErr(ctx, "create fund account", err)
	}
	b := BeneficiaryRecord{HostID: p.UserID, Provider: s.deps.Provider.Name(), Method: in.Method, ContactID: contactID,
		FundAccountID: fa, HolderName: in.HolderName, ValidationStatus: "pending", NameReview: "pending", Status: "active"}
	if in.Method == "bank_account" {
		b.AccountLast4, b.IFSC = in.AccountNumber[len(in.AccountNumber)-4:], in.IFSC
	} else {
		b.VPAMasked = MaskVPA(in.VPA)
	}
	v, err := s.deps.Provider.ValidateFundAccount(ctx, fa, p.UserID)
	if err != nil {
		// The fund account exists; validation is retried by the sync job.
		slog.WarnContext(ctx, "fund account validation start failed", "host_id", p.UserID, "err", err)
		b.ValidationStatus = "not_started"
	} else {
		b.ValidationID = v.ID
		applyValidation(&b, v)
	}
	if err := s.deps.Repo.SaveBeneficiary(ctx, b, p.UserID); err != nil {
		if errors.Is(err, ErrDestinationInUse) {
			return PayoutMethod{}, apperr.BusinessRule("payout_method_in_use", "this payout destination is already used by another account")
		}
		return PayoutMethod{}, apperr.Internal(err)
	}
	return wireMethod(b), nil
}

func applyValidation(b *BeneficiaryRecord, v Validation) {
	switch v.Status {
	case ValidationCompleted:
		b.ValidationStatus = "completed"
		b.ValidationAccountStatus = v.AccountStatus
		b.RegisteredName = v.RegisteredName
	case ValidationFailed:
		b.ValidationStatus = "failed"
	default:
		b.ValidationStatus = "pending"
	}
}

func (s *Service) providerErr(ctx context.Context, op string, err error) error {
	slog.ErrorContext(ctx, "payout provider call failed", "op", op, "err", err)
	if errors.Is(err, ErrProviderRejected) {
		return apperr.BusinessRule("payout_method_rejected", "the payout provider rejected these details; check them and try again")
	}
	return errProviderDown
}

// ---------------------------------------------------------------- withdrawals (host)

// RequestWithdrawal: POST /v1/host/withdrawals.
//  1. 503 payouts_not_enabled until PAYOUTS_ENABLED (checked first: no Beans move).
//  2. Account not restricted; active Verified Host; payout method verified.
//  3. One transaction: lock bean_available; one open withdrawal per host;
//     MinWithdrawalBeans ≤ beans ≤ available; post ledger.WithdrawalRequested
//     (Beans reserved) and insert the withdrawal (status requested).
func (s *Service) RequestWithdrawal(ctx context.Context, p auth.Principal, in WithdrawalRequest) (Withdrawal, error) {
	if !s.deps.Enabled {
		return Withdrawal{}, errNotEnabled
	}
	if s.deps.Repo == nil {
		return Withdrawal{}, errDB
	}
	if in.Beans < s.deps.Rules.MinWithdrawalBeans() {
		return Withdrawal{}, apperr.BusinessRule("below_minimum_withdrawal",
			fmt.Sprintf("the minimum withdrawal is %d Beans", s.deps.Rules.MinWithdrawalBeans()))
	}
	if p.Restricted() {
		return Withdrawal{}, apperr.BusinessRule("account_restricted", "this account is restricted")
	}
	el, err := s.deps.Repo.Eligibility(ctx, p.UserID)
	if err != nil {
		return Withdrawal{}, apperr.Internal(err)
	}
	if !el.HostApproved {
		return Withdrawal{}, apperr.BusinessRule("host_not_active", "only active hosts can withdraw")
	}
	if !el.Verified {
		return Withdrawal{}, apperr.BusinessRule("verification_required", "complete Verified Host verification before withdrawing")
	}
	if !el.PayoutVerified {
		return Withdrawal{}, apperr.BusinessRule("payout_method_missing", "add and verify a payout method first")
	}
	// The processing fee comes out of the amount: the host receives gross less
	// fee (PAYOUT_FEE_BPS, 5% by founder decision 10 Dec 2026; no PAN, no TDS).
	gross := s.deps.Rules.PaiseForBeans(in.Beans)
	fee := s.deps.Rules.WithdrawalFeePaise(gross)
	now := s.deps.Clock.Now()
	w, err := s.deps.Repo.RequestWithdrawal(ctx, p.UserID, in.Beans, gross, fee, el.FundAccountID, func(id string) ledger.Entry {
		return ledger.WithdrawalRequested(p.UserID, id, in.Beans, now)
	})
	switch {
	case errors.Is(err, ErrInsufficient):
		return Withdrawal{}, apperr.BusinessRule("insufficient_available_beans", "not enough withdrawable Beans")
	case errors.Is(err, ErrOpenWithdrawal):
		return Withdrawal{}, apperr.BusinessRule("withdrawal_in_progress", "you already have a withdrawal in progress")
	case err != nil:
		return Withdrawal{}, apperr.Internal(err)
	}
	s.hint(ctx, p.UserID)
	return w, nil
}

// CancelWithdrawal: POST /v1/host/withdrawals/{id}/cancel (only while
// still awaiting review). The reserved Beans return to available.
func (s *Service) CancelWithdrawal(ctx context.Context, p auth.Principal, id string) (Withdrawal, error) {
	if s.deps.Repo == nil {
		return Withdrawal{}, errDB
	}
	w, ok, err := s.deps.Repo.Withdrawal(ctx, id)
	if err != nil {
		return Withdrawal{}, apperr.Internal(err)
	}
	if !ok || w.HostID != p.UserID {
		return Withdrawal{}, apperr.NotFound("withdrawal")
	}
	out, err := s.deps.Repo.Release(ctx, id, []string{WRequested}, WCancelled, p.UserID, "cancelled by host", s.deps.Clock.Now())
	if errors.Is(err, ErrWithdrawalState) {
		return Withdrawal{}, errWrongState
	}
	if err != nil {
		return Withdrawal{}, apperr.Internal(err)
	}
	s.hint(ctx, p.UserID)
	return Withdrawal{Id: out.ID, Beans: out.Beans, AmountPaise: out.AmountPaise, FeePaise: out.FeePaise, NetPaise: out.AmountPaise - out.FeePaise, Status: out.Status, RequestedAt: out.RequestedAt}, nil
}

// ListWithdrawals: GET /v1/host/withdrawals (own withdrawals, newest first).
// Reading history works even while payouts are disabled.
func (s *Service) ListWithdrawals(ctx context.Context, p auth.Principal, page PageRequest) (Page[Withdrawal], error) {
	if s.deps.Repo == nil {
		return Page[Withdrawal]{}, errDB
	}
	items, next, err := s.deps.Repo.ListWithdrawals(ctx, p.UserID, page.Cursor, page.Limit)
	if errors.Is(err, ErrBadCursor) {
		return Page[Withdrawal]{}, apperr.Validation(map[string]string{"cursor": "invalid"})
	}
	if err != nil {
		return Page[Withdrawal]{}, apperr.Internal(err)
	}
	if items == nil {
		items = []Withdrawal{}
	}
	out := Page[Withdrawal]{Items: items}
	if next != "" {
		out.NextCursor = &next
	}
	return out, nil
}

// ---------------------------------------------------------------- finance workflow

func (s *Service) staffWithdrawal(ctx context.Context, staff auth.Principal, id string) (WithdrawalRecord, error) {
	w, ok, err := s.deps.Repo.Withdrawal(ctx, id)
	if err != nil {
		return w, apperr.Internal(err)
	}
	if !ok {
		return w, apperr.NotFound("withdrawal")
	}
	if w.HostID == staff.UserID {
		return w, errOwnWithdrawal
	}
	return w, nil
}

// riskCheck re-validates the host at approval time: the request may be days old.
func (s *Service) riskCheck(ctx context.Context, w WithdrawalRecord) (Eligibility, BeneficiaryRecord, error) {
	el, err := s.deps.Repo.Eligibility(ctx, w.HostID)
	if err != nil {
		return el, BeneficiaryRecord{}, apperr.Internal(err)
	}
	if !el.AccountActive {
		return el, BeneficiaryRecord{}, apperr.BusinessRule("account_restricted", "the host account is restricted, suspended or banned")
	}
	if !el.HostApproved {
		return el, BeneficiaryRecord{}, apperr.BusinessRule("host_not_active", "the host is no longer active")
	}
	if !el.Verified {
		return el, BeneficiaryRecord{}, apperr.BusinessRule("verification_required", "the host is not a Verified Host")
	}
	if !el.PayoutVerified {
		return el, BeneficiaryRecord{}, apperr.BusinessRule("payout_method_missing", "the host has no verified payout method")
	}
	b, _, err := s.deps.Repo.Beneficiary(ctx, w.HostID)
	if err != nil {
		return el, b, apperr.Internal(err)
	}
	return el, b, nil
}

func (s *Service) modeFor(b BeneficiaryRecord) string {
	if b.Method == "vpa" {
		return "UPI"
	}
	return s.deps.DefaultMode
}

// ApproveWithdrawal: POST /v1/admin/finance/withdrawals/{id}/approve (finance).
// Re-checks eligibility, then creates the first payout attempt and submits it.
func (s *Service) ApproveWithdrawal(ctx context.Context, staff auth.Principal, id string, in ReviewRequest) (AdminWithdrawalDetail, error) {
	return s.startAttempt(ctx, staff, id, []string{WRequested}, "approved", in.Note)
}

// RetryWithdrawal: POST /v1/admin/finance/withdrawals/{id}/retry (finance),
// after a failed or reversed attempt. A new attempt gets a new idempotency key.
func (s *Service) RetryWithdrawal(ctx context.Context, staff auth.Principal, id string, in ReviewRequest) (AdminWithdrawalDetail, error) {
	return s.startAttempt(ctx, staff, id, []string{WAttention}, "retried", in.Note)
}

func (s *Service) startAttempt(ctx context.Context, staff auth.Principal, id string, from []string, verb, note string) (AdminWithdrawalDetail, error) {
	if err := s.ready(); err != nil {
		return AdminWithdrawalDetail{}, err
	}
	w, err := s.staffWithdrawal(ctx, staff, id)
	if err != nil {
		return AdminWithdrawalDetail{}, err
	}
	_, b, err := s.riskCheck(ctx, w)
	if err != nil {
		return AdminWithdrawalDetail{}, err
	}
	at, err := s.deps.Repo.StartAttempt(ctx, id, from, staff.UserID, note, s.modeFor(b), b.FundAccountID, s.deps.Provider.Name())
	if errors.Is(err, ErrWithdrawalState) {
		return AdminWithdrawalDetail{}, errWrongState
	}
	if err != nil {
		return AdminWithdrawalDetail{}, apperr.Internal(err)
	}
	slog.InfoContext(ctx, "payout attempt started", "withdrawal_id", id, "attempt_id", at.ID, "action", verb)
	s.submit(ctx, at, "staff:"+staff.UserID)
	return s.AdminWithdrawalDetail(ctx, id)
}

// submit sends an attempt to the provider and applies the answer. A network
// failure leaves the attempt 'creating'; the sync job re-sends it with the
// same idempotency key, so it can never pay twice.
func (s *Service) submit(ctx context.Context, at AttemptRecord, actor string) {
	pp, err := s.deps.Provider.CreatePayout(ctx, PayoutRequest{
		IdempotencyKey: at.IdempotencyKey, ReferenceID: at.ID, FundAccountID: at.FundAccountID,
		AmountPaise: at.AmountPaise, Mode: at.Mode, Narration: "Dashuri host payout",
		Notes: map[string]string{"withdrawal_id": at.WithdrawalID, "attempt_id": at.ID},
	})
	if errors.Is(err, ErrProviderRejected) {
		pp = ProviderPayout{Status: PayoutFailed, FailureReason: truncate(err.Error(), 300)}
	} else if err != nil {
		slog.WarnContext(ctx, "payout submit failed; will retry with the same idempotency key", "attempt_id", at.ID, "err", err)
		return
	}
	s.apply(ctx, at.ID, pp, actor)
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// apply records a provider snapshot; logs instead of failing the caller.
func (s *Service) apply(ctx context.Context, attemptID string, pp ProviderPayout, actor string) (AttemptTransition, error) {
	tr, err := s.deps.Repo.ApplyAttempt(ctx, attemptID, pp, actor, s.deps.Clock.Now())
	if err != nil {
		slog.ErrorContext(ctx, "apply payout status failed", "attempt_id", attemptID, "status", pp.Status, "err", err)
		return tr, err
	}
	if tr.Changed {
		s.hint(ctx, tr.Attempt.HostID)
	}
	return tr, nil
}

// RejectWithdrawal: POST /v1/admin/finance/withdrawals/{id}/reject (finance).
// Only before any attempt; the reserved Beans return to the host.
func (s *Service) RejectWithdrawal(ctx context.Context, staff auth.Principal, id string, in ReviewRequest) (AdminWithdrawalDetail, error) {
	return s.release(ctx, staff, id, []string{WRequested}, WRejected, in.Note)
}

// ReleaseWithdrawal: POST /v1/admin/finance/withdrawals/{id}/release
// (finance). Abandons a withdrawal whose attempts failed; Beans return.
func (s *Service) ReleaseWithdrawal(ctx context.Context, staff auth.Principal, id string, in ReviewRequest) (AdminWithdrawalDetail, error) {
	return s.release(ctx, staff, id, []string{WAttention}, WFailed, in.Note)
}

func (s *Service) release(ctx context.Context, staff auth.Principal, id string, from []string, to, note string) (AdminWithdrawalDetail, error) {
	if s.deps.Repo == nil {
		return AdminWithdrawalDetail{}, errDB
	}
	if _, err := s.staffWithdrawal(ctx, staff, id); err != nil {
		return AdminWithdrawalDetail{}, err
	}
	w, err := s.deps.Repo.Release(ctx, id, from, to, staff.UserID, note, s.deps.Clock.Now())
	if errors.Is(err, ErrWithdrawalState) {
		return AdminWithdrawalDetail{}, errWrongState
	}
	if err != nil {
		return AdminWithdrawalDetail{}, apperr.Internal(err)
	}
	s.hint(ctx, w.HostID)
	return s.AdminWithdrawalDetail(ctx, id)
}

// SyncWithdrawal: POST /v1/admin/finance/withdrawals/{id}/sync (finance).
func (s *Service) SyncWithdrawal(ctx context.Context, staff auth.Principal, id string) (AdminWithdrawalDetail, error) {
	if err := s.ready(); err != nil {
		return AdminWithdrawalDetail{}, err
	}
	at, ok, err := s.deps.Repo.LiveAttempt(ctx, id)
	if err != nil {
		return AdminWithdrawalDetail{}, apperr.Internal(err)
	}
	if ok {
		if err := s.syncAttempt(ctx, at, "staff:"+staff.UserID); err != nil {
			return AdminWithdrawalDetail{}, errProviderDown
		}
	}
	return s.AdminWithdrawalDetail(ctx, id)
}

// syncAttempt re-reads an attempt from the provider. An attempt that never
// got a provider id is looked up by reference, and re-sent with the same
// idempotency key if the provider has no record of it.
func (s *Service) syncAttempt(ctx context.Context, at AttemptRecord, actor string) error {
	if at.ProviderPayoutID != "" {
		pp, err := s.deps.Provider.Payout(ctx, at.ProviderPayoutID)
		if err != nil {
			return err
		}
		_, err = s.apply(ctx, at.ID, pp, actor)
		return err
	}
	found, err := s.deps.Provider.PayoutsByReference(ctx, at.ID)
	if err != nil {
		return err
	}
	if len(found) > 0 {
		_, err = s.apply(ctx, at.ID, found[0], actor)
		return err
	}
	if at.Status == AttemptCreating && s.deps.Clock.Now().Sub(at.CreatedAt) > time.Minute {
		s.submit(ctx, at, actor)
	}
	return nil
}

// ReviewBeneficiary: POST /v1/admin/finance/beneficiaries/{hostId}/review
// (finance): the bank-registered name must match the host's verified identity.
func (s *Service) ReviewBeneficiary(ctx context.Context, staff auth.Principal, hostID string, in BeneficiaryReviewRequest) (AdminBeneficiaryRow, error) {
	if s.deps.Repo == nil {
		return AdminBeneficiaryRow{}, errDB
	}
	if hostID == staff.UserID {
		return AdminBeneficiaryRow{}, errOwnWithdrawal
	}
	_, err := s.deps.Repo.ReviewBeneficiary(ctx, hostID, staff.UserID, in.Decision == "approve", in.Note)
	if errors.Is(err, ErrBeneficiaryState) {
		return AdminBeneficiaryRow{}, apperr.Conflict("validation_incomplete", "approve only after the provider validation completed with an active account")
	}
	if errors.Is(err, ErrNotFound) {
		return AdminBeneficiaryRow{}, apperr.NotFound("payout_method")
	}
	if err != nil {
		return AdminBeneficiaryRow{}, apperr.Internal(err)
	}
	rows, _, err := s.deps.Repo.AdminBeneficiaries(ctx, AdminBeneficiaryFilter{HostID: hostID, Limit: 1})
	if err != nil || len(rows) == 0 {
		return AdminBeneficiaryRow{}, apperr.Internal(err)
	}
	return rows[0], nil
}

// ---------------------------------------------------------------- webhooks

type providerEvent struct {
	Event   string                     `json:"event"`
	Payload map[string]json.RawMessage `json:"payload"`
}

func (e providerEvent) entity(key string, dst any) bool {
	raw, ok := e.Payload[key]
	if !ok {
		return false
	}
	var w struct {
		Entity json.RawMessage `json:"entity"`
	}
	return json.Unmarshal(raw, &w) == nil && len(w.Entity) > 0 && json.Unmarshal(w.Entity, dst) == nil
}

// ProviderWebhook: POST /v1/webhooks/razorpayx. Signature verified over the
// raw body; deliveries deduplicated by provider event id; every event is
// re-fetched from the provider before anything changes.
func (s *Service) ProviderWebhook(ctx context.Context, raw []byte, headers map[string]string) error {
	if err := s.ready(); err != nil {
		return err
	}
	if !s.deps.Provider.VerifyWebhook(raw, headers["X-Razorpay-Signature"]) {
		slog.WarnContext(ctx, "payout webhook signature rejected")
		return apperr.Unauthenticated("invalid webhook signature")
	}
	var ev providerEvent
	if err := json.Unmarshal(raw, &ev); err != nil || ev.Event == "" {
		return apperr.Validation(map[string]string{"body": "invalid_json"})
	}
	var ent struct {
		ID          string  `json:"id"`
		ReferenceID *string `json:"reference_id"`
	}
	switch {
	case strings.HasPrefix(ev.Event, "payout."):
		ev.entity("payout", &ent)
	case strings.HasPrefix(ev.Event, "fund_account.validation."):
		ev.entity("fund_account.validation", &ent)
	}
	eventID := strings.TrimSpace(headers["X-Razorpay-Event-Id"])
	if eventID == "" {
		h := hashHex(raw)
		eventID = "sha256:" + h
	}
	prov := s.deps.Provider.Name()
	process, err := s.deps.Repo.BeginWebhook(ctx, prov, eventID, ev.Event, ent.ID, raw)
	if err != nil {
		return apperr.Internal(err)
	}
	if !process {
		return nil
	}
	outcome, perr := "ignored", error(nil)
	switch {
	case strings.HasPrefix(ev.Event, "payout.") && ent.ID != "":
		outcome, perr = s.applyPayoutEvent(ctx, ent.ID, ent.ReferenceID)
	case strings.HasPrefix(ev.Event, "fund_account.validation.") && ent.ID != "":
		outcome, perr = s.applyValidationEvent(ctx, ent.ID)
	}
	errText := ""
	if perr != nil {
		outcome, errText = "error", perr.Error()
	}
	if err := s.deps.Repo.FinishWebhook(ctx, prov, eventID, outcome, errText); err != nil {
		return apperr.Internal(err)
	}
	if perr != nil {
		slog.ErrorContext(ctx, "payout webhook processing failed", "event", ev.Event, "event_id", eventID, "err", perr)
		return apperr.Unavailable("webhook_processing_failed", "event could not be processed; retry")
	}
	return nil
}

func (s *Service) applyPayoutEvent(ctx context.Context, payoutID string, ref *string) (string, error) {
	at, ok, err := s.deps.Repo.AttemptByProviderID(ctx, payoutID)
	if err != nil {
		return "", err
	}
	if !ok && ref != nil && *ref != "" {
		at, ok, err = s.deps.Repo.Attempt(ctx, *ref)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return "", err
		}
	}
	if !ok {
		return "ignored", nil // a payout made from the dashboard, not by Dashuri
	}
	pp, err := s.deps.Provider.Payout(ctx, payoutID)
	if err != nil {
		return "", err
	}
	if pp.ReferenceID != "" && pp.ReferenceID != at.ID {
		return "", fmt.Errorf("payout %s reference %s does not match attempt %s", payoutID, pp.ReferenceID, at.ID)
	}
	if _, err := s.apply(ctx, at.ID, pp, "provider:"+s.deps.Provider.Name()); err != nil {
		return "", err
	}
	return "applied", nil
}

func (s *Service) applyValidationEvent(ctx context.Context, validationID string) (string, error) {
	v, err := s.deps.Provider.Validation(ctx, validationID)
	if err != nil {
		return "", err
	}
	_, found, err := s.deps.Repo.ApplyValidation(ctx, v)
	if err != nil {
		return "", err
	}
	if !found {
		return "ignored", nil
	}
	return "applied", nil
}

// ---------------------------------------------------------------- jobs

// SyncPayouts is the `sync-razorpayx-payouts` job: open attempts and pending
// validations are re-read from the provider (lost webhooks, lost create
// responses).
func (s *Service) SyncPayouts(ctx context.Context) (attempts, validations int, err error) {
	if err := s.ready(); err != nil {
		return 0, 0, err
	}
	open, err := s.deps.Repo.OpenAttempts(ctx, 500)
	if err != nil {
		return 0, 0, err
	}
	for _, at := range open {
		if err := s.syncAttempt(ctx, at, "system:sync-razorpayx-payouts"); err != nil {
			slog.WarnContext(ctx, "payout sync failed", "attempt_id", at.ID, "err", err)
			continue
		}
		attempts++
	}
	pending, err := s.deps.Repo.PendingValidations(ctx, 200)
	if err != nil {
		return attempts, 0, err
	}
	for _, b := range pending {
		var v Validation
		if b.ValidationID == "" {
			v, err = s.deps.Provider.ValidateFundAccount(ctx, b.FundAccountID, b.HostID)
		} else {
			v, err = s.deps.Provider.Validation(ctx, b.ValidationID)
		}
		if err != nil {
			slog.WarnContext(ctx, "validation sync failed", "host_id", b.HostID, "err", err)
			continue
		}
		if _, _, err := s.deps.Repo.ApplyValidation(ctx, v); err != nil {
			return attempts, validations, err
		}
		validations++
	}
	return attempts, validations, nil
}
