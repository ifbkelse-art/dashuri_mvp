// Package manualpayout is the "manual" payouts.PayoutProvider (2 Dec 2026):
// finance pays hosts by hand from the business bank account (SBI) by UPI,
// then records the bank reference (UTR) in the finance console.
//
// Nothing is sent anywhere. The provider only gives the existing payout flow
// (approve → attempt → paid / failed → retry / release, all ledger-backed and
// audited) the ids it expects:
//
//   - payout destinations are UPI ids only; the fund account id is
//     "upi:<vpa>", so the withdrawal and attempt snapshot the exact UPI id
//     finance must pay (bank account numbers are never stored);
//   - validation completes immediately; finance checks the registered name in
//     their own UPI app during the name review instead of a penny drop;
//   - a payout stays "queued" until finance marks it paid (with the UTR) or
//     failed (payouts.Service.MarkPaid / MarkFailed).
package manualpayout

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"dashuri/backend/internal/modules/payouts"
)

// FundAccountPrefix marks a manual UPI destination.
const FundAccountPrefix = "upi:"

var vpaRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,255}@[a-z][a-z0-9.-]{1,63}$`)

// Provider implements payouts.PayoutProvider for hand-made bank transfers.
type Provider struct{}

var _ payouts.PayoutProvider = Provider{}

func (Provider) Name() string        { return payouts.ManualProvider }
func (Provider) Environment() string { return "live" }

func (Provider) CreateContact(_ context.Context, _ string, referenceID string) (string, error) {
	return "manual:" + referenceID, nil
}

// CreateFundAccount accepts UPI ids only.
func (Provider) CreateFundAccount(_ context.Context, _ string, m payouts.PayoutMethodInput) (string, error) {
	if m.Method != "vpa" {
		return "", fmt.Errorf("%w: manual payouts support UPI ids only", payouts.ErrProviderRejected)
	}
	vpa := strings.ToLower(strings.TrimSpace(m.VPA))
	if !vpaRE.MatchString(vpa) {
		return "", fmt.Errorf("%w: invalid UPI id", payouts.ErrProviderRejected)
	}
	return FundAccountPrefix + vpa, nil
}

func completed(id string) payouts.Validation {
	return payouts.Validation{ID: id, Status: payouts.ValidationCompleted, AccountStatus: "active"}
}

// ValidateFundAccount completes at once: the name check is done by finance in
// their UPI app before approving the payout method.
func (Provider) ValidateFundAccount(_ context.Context, _ string, referenceID string) (payouts.Validation, error) {
	return completed("manual:" + referenceID), nil
}

func (Provider) Validation(_ context.Context, id string) (payouts.Validation, error) {
	return completed(id), nil
}

func payoutID(referenceID string) string { return "manual_" + referenceID }

// CreatePayout records nothing externally: the payout waits for finance.
// Idempotent: the same attempt always maps to the same id.
func (Provider) CreatePayout(_ context.Context, in payouts.PayoutRequest) (payouts.ProviderPayout, error) {
	if !strings.HasPrefix(in.FundAccountID, FundAccountPrefix) {
		return payouts.ProviderPayout{}, fmt.Errorf("%w: not a manual UPI destination", payouts.ErrProviderRejected)
	}
	return payouts.ProviderPayout{ID: payoutID(in.ReferenceID), Status: payouts.PayoutQueued, ReferenceID: in.ReferenceID,
		FundAccountID: in.FundAccountID, AmountPaise: in.AmountPaise}, nil
}

// Payout reports "queued": only finance's mark-paid / mark-failed moves a
// manual payout on (a queued snapshot never moves an attempt backwards).
func (Provider) Payout(_ context.Context, id string) (payouts.ProviderPayout, error) {
	return payouts.ProviderPayout{ID: id, Status: payouts.PayoutQueued, ReferenceID: strings.TrimPrefix(id, "manual_")}, nil
}

func (Provider) PayoutsByReference(_ context.Context, referenceID string) ([]payouts.ProviderPayout, error) {
	return []payouts.ProviderPayout{{ID: payoutID(referenceID), Status: payouts.PayoutQueued, ReferenceID: referenceID}}, nil
}

// VerifyWebhook: there are no manual-payout webhooks.
func (Provider) VerifyWebhook([]byte, string) bool { return false }

// PayTo returns the UPI id in a manual fund account id ("" otherwise).
func PayTo(fundAccountID string) string {
	if v, ok := strings.CutPrefix(fundAccountID, FundAccountPrefix); ok {
		return v
	}
	return ""
}
