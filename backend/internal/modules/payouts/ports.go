package payouts

import (
	"context"
	"errors"
	"time"
)

// PayoutProvider is the provider-independent boundary for paying hosts.
// RazorpayX implements it (internal/adapters/razorpay, Payouts). Another
// provider, or a bank bulk-upload exporter, can replace it without changes to
// the ledger, the withdrawal tables or the HTTP contract.
//
// Raw bank account numbers pass through CreateFundAccount to the provider
// and are never stored or logged by Dashuri.
type PayoutProvider interface {
	Name() string        // stored with every attempt, e.g. "razorpayx"
	Environment() string // "test" | "live"

	CreateContact(ctx context.Context, name, referenceID string) (contactID string, err error)
	CreateFundAccount(ctx context.Context, contactID string, m PayoutMethodInput) (fundAccountID string, err error)
	// ValidateFundAccount starts a penny drop (bank) or VPA check.
	ValidateFundAccount(ctx context.Context, fundAccountID, referenceID string) (Validation, error)
	Validation(ctx context.Context, validationID string) (Validation, error)

	// CreatePayout must be idempotent on in.IdempotencyKey: the same key
	// never pays twice, even when the first response was lost.
	CreatePayout(ctx context.Context, in PayoutRequest) (ProviderPayout, error)
	Payout(ctx context.Context, payoutID string) (ProviderPayout, error)
	// PayoutsByReference finds payouts created with our reference id, to
	// recover an attempt whose create response never arrived.
	PayoutsByReference(ctx context.Context, referenceID string) ([]ProviderPayout, error)

	VerifyWebhook(raw []byte, signature string) bool
}

// Provider errors.
var (
	ErrProviderNotFound = errors.New("payout provider: not found")
	// ErrProviderRejected: a 4xx; retrying the same request will not help.
	ErrProviderRejected = errors.New("payout provider: request rejected")
)

// PayoutMethodInput is what a host submits. AccountNumber is used once,
// passed to the provider, and dropped.
type PayoutMethodInput struct {
	Method        string // bank_account | vpa
	HolderName    string
	AccountNumber string
	IFSC          string
	VPA           string
}

// Validation statuses.
const (
	ValidationCreated   = "created"
	ValidationCompleted = "completed"
	ValidationFailed    = "failed"
)

type Validation struct {
	ID             string
	Status         string // created | completed | failed
	AccountStatus  string // active | invalid ("" until completed)
	RegisteredName string // name the bank / UPI app returned
}

type PayoutRequest struct {
	IdempotencyKey string
	ReferenceID    string // attempt id
	FundAccountID  string
	AmountPaise    int64
	Mode           string // IMPS | NEFT | RTGS | UPI
	Narration      string
	Notes          map[string]string
}

// Provider payout statuses (RazorpayX vocabulary, used as the neutral one).
const (
	PayoutQueued     = "queued"
	PayoutPending    = "pending" // waiting for approval in the provider dashboard workflow
	PayoutRejected   = "rejected"
	PayoutProcessing = "processing"
	PayoutProcessed  = "processed"
	PayoutCancelled  = "cancelled"
	PayoutReversed   = "reversed"
	PayoutFailed     = "failed"
)

type ProviderPayout struct {
	ID            string
	Status        string
	ReferenceID   string
	FundAccountID string
	AmountPaise   int64
	FeesPaise     *int64
	TaxPaise      *int64
	UTR           string
	FailureReason string
	CreatedAt     time.Time
}

// IsFinalFailure: the attempt will never pay (Beans stay reserved until
// finance retries or releases the withdrawal).
func IsFinalFailure(status string) bool {
	switch status {
	case PayoutRejected, PayoutCancelled, PayoutFailed, PayoutReversed:
		return true
	}
	return false
}
