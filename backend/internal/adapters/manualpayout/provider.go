// Package manualpayout is the "manual" payouts.PayoutProvider (2 Dec 2026):
// finance pays hosts by hand from the business bank account (SBI), by UPI or
// bank transfer, then records the bank reference (UTR) in the finance console.
//
// Nothing is sent anywhere. The provider only gives the existing payout flow
// (approve → attempt → paid / failed → retry / release, all ledger-backed and
// audited) the ids it expects:
//
//   - the fund account id is the destination, so the withdrawal and attempt
//     snapshot exactly what finance must pay: "upi:<vpa>", or "bank:<sealed>"
//     where the account number and IFSC are AES-256-GCM encrypted with
//     PAYOUT_DATA_KEY. Without that key only UPI ids are accepted;
//   - validation completes immediately; finance checks the name their bank or
//     UPI app shows instead of a penny drop;
//   - a payout stays "queued" until finance marks it paid (with the UTR) or
//     failed (payouts.Service.MarkPaid / MarkFailed).
package manualpayout

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"

	"dashuri/backend/internal/modules/payouts"
)

// Fund account id prefixes.
const (
	FundAccountPrefix = "upi:"
	bankPrefix        = "bank:"
)

var vpaRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,255}@[a-z][a-z0-9.-]{1,63}$`)

// Provider implements payouts.PayoutProvider for hand-made transfers. The
// zero value accepts UPI ids only.
type Provider struct {
	aead cipher.AEAD
	key  []byte
}

var (
	_ payouts.PayoutProvider = Provider{}
	_ payouts.HandPaid       = Provider{}
)

// New returns a provider that also keeps bank accounts, encrypted with the
// 32-byte key. An empty key gives a UPI-only provider.
func New(key []byte) (Provider, error) {
	if len(key) == 0 {
		return Provider{}, nil
	}
	if len(key) != 32 {
		return Provider{}, fmt.Errorf("manualpayout: the data key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return Provider{}, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return Provider{}, err
	}
	return Provider{aead: aead, key: append([]byte(nil), key...)}, nil
}

// BankAccounts reports whether bank accounts can be kept.
func (p Provider) BankAccounts() bool { return p.aead != nil }

// seal is deterministic on purpose (the nonce is a keyed hash of the text), so
// the unique fund account id still stops two hosts sharing one account.
func (p Provider) seal(plain string) string {
	mac := hmac.New(sha256.New, p.key)
	mac.Write([]byte("nonce|" + plain))
	nonce := mac.Sum(nil)[:p.aead.NonceSize()]
	return bankPrefix + base64.RawURLEncoding.EncodeToString(p.aead.Seal(nonce, nonce, []byte(plain), nil))
}

// Destination reads a fund account id back for finance.
func (p Provider) Destination(fundAccountID string) (string, string, bool) {
	if v, ok := strings.CutPrefix(fundAccountID, FundAccountPrefix); ok {
		return v, "", true
	}
	v, ok := strings.CutPrefix(fundAccountID, bankPrefix)
	if !ok || p.aead == nil {
		return "", "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(v)
	if err != nil || len(raw) <= p.aead.NonceSize() {
		return "", "", false
	}
	plain, err := p.aead.Open(nil, raw[:p.aead.NonceSize()], raw[p.aead.NonceSize():], nil)
	if err != nil {
		return "", "", false
	}
	ifsc, account, ok := strings.Cut(string(plain), ":")
	if !ok {
		return "", "", false
	}
	return account, ifsc, true
}

func (Provider) Name() string        { return payouts.ManualProvider }
func (Provider) Environment() string { return "live" }

func (Provider) CreateContact(_ context.Context, _ string, referenceID string) (string, error) {
	return "manual:" + referenceID, nil
}

// CreateFundAccount accepts a UPI id, or a bank account when a data key is set.
func (p Provider) CreateFundAccount(_ context.Context, _ string, m payouts.PayoutMethodInput) (string, error) {
	switch {
	case m.Method == "vpa":
		vpa := strings.ToLower(strings.TrimSpace(m.VPA))
		if !vpaRE.MatchString(vpa) {
			return "", fmt.Errorf("%w: invalid UPI id", payouts.ErrProviderRejected)
		}
		return FundAccountPrefix + vpa, nil
	case m.Method == "bank_account" && p.aead != nil && m.AccountNumber != "" && m.IFSC != "":
		return p.seal(strings.ToUpper(m.IFSC) + ":" + m.AccountNumber), nil
	}
	return "", fmt.Errorf("%w: unsupported payout destination", payouts.ErrProviderRejected)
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
	if !strings.HasPrefix(in.FundAccountID, FundAccountPrefix) && !strings.HasPrefix(in.FundAccountID, bankPrefix) {
		return payouts.ProviderPayout{}, fmt.Errorf("%w: not a manual payout destination", payouts.ErrProviderRejected)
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
