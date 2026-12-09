package payouts

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"dashuri/backend/internal/modules/economy"
	"dashuri/backend/internal/modules/ledger"
	"dashuri/backend/internal/platform/apperr"
	"dashuri/backend/internal/platform/clock"
)

// Deps are the ports this module needs; wired in internal/app/wire_payouts.go.
type Deps struct {
	Rules    economy.Rules
	Repo     Repository     // nil → 503 database_unavailable
	Provider PayoutProvider // nil → 503 payouts_not_configured (no RazorpayX credentials)
	Enabled  bool           // PAYOUTS_ENABLED
	Clock    clock.Clock
	// DefaultMode is the transfer mode for bank accounts (IMPS by default).
	// UPI ids always use UPI.
	DefaultMode string
	// MaxMethodChangesPerDay bounds payout-method changes (each costs a
	// provider validation fee and is a takeover signal). Default 3.
	MaxMethodChangesPerDay int
	Events                 Publisher // optional realtime hints
}

// Publisher sends realtime hints (satisfied by wiring.Publisher).
type Publisher interface {
	Publish(ctx context.Context, channel, event string, payload any) error
}

// Eligibility is what a host needs before requesting a withdrawal.
type Eligibility struct {
	HostApproved bool
	// Verified: staff matched the face video and photo and judged the age
	// (hosting.hosts.verification_status). No identity document.
	Verified       bool
	PayoutVerified bool // active beneficiary: bank validation completed + name approved by finance
	FundAccountID  string
	AccountActive  bool // identity.accounts.status = 'active' (not restricted/suspended/banned)
}

// HandPaid is a provider whose payouts a person makes (manual): it says
// whether it can keep bank account details, and reads a destination back so
// finance can pay it.
type HandPaid interface {
	BankAccounts() bool
	// Destination returns the UPI id (ifsc empty) or the bank account number
	// and IFSC held in a fund account id.
	Destination(fundAccountID string) (payTo, ifsc string, ok bool)
}

// Withdrawal statuses (payouts.withdrawals.status).
const (
	WRequested  = "requested"
	WProcessing = "processing"
	WAttention  = "attention" // an attempt failed or was reversed; Beans still reserved
	WPaid       = "paid"
	WFailed     = "failed" // abandoned after attempts; Beans released
	WRejected   = "rejected"
	WCancelled  = "cancelled"
)

// Attempt statuses: provider statuses plus "creating" (stored, not yet
// acknowledged by the provider).
const AttemptCreating = "creating"

var (
	ErrInsufficient     = errors.New("payouts: insufficient available beans")
	ErrNotHost          = errors.New("payouts: no host record")
	ErrOpenWithdrawal   = errors.New("payouts: host already has an open withdrawal")
	ErrWithdrawalState  = errors.New("payouts: withdrawal is not in a state that allows this")
	ErrNotFound         = errors.New("payouts: not found")
	ErrBeneficiaryState = errors.New("payouts: payout method not in a state that allows this")
	// ErrDestinationInUse: another host already has this payout destination.
	ErrDestinationInUse = errors.New("payouts: payout destination already used by another host")
)

// BeneficiaryRecord is one payouts.beneficiaries row. It never holds a full
// account number.
type BeneficiaryRecord struct {
	HostID                  string
	Provider                string
	Method                  string
	ContactID               string
	FundAccountID           string
	HolderName              string
	AccountLast4            string
	IFSC                    string
	VPAMasked               string
	ValidationID            string
	ValidationStatus        string // not_started | pending | completed | failed
	ValidationAccountStatus string // active | invalid
	RegisteredName          string
	NameReview              string // pending | approved | rejected
	NameVerified            bool
	Status                  string // active | disabled
	UpdatedAt               time.Time
}

// WithdrawalRecord is one payouts.withdrawals row.
type WithdrawalRecord struct {
	ID            string
	HostID        string
	Beans         int64
	AmountPaise   int64
	TDSPaise      int64
	FeePaise      int64
	Status        string
	FundAccountID string
	RequestedAt   time.Time
}

// AttemptRecord is one payouts.payout_attempts row.
type AttemptRecord struct {
	ID               string
	WithdrawalID     string
	HostID           string
	Provider         string
	IdempotencyKey   string
	ProviderPayoutID string
	Status           string
	Mode             string
	AmountPaise      int64
	FundAccountID    string
	CreatedAt        time.Time
}

// AttemptTransition reports what ApplyAttempt changed.
type AttemptTransition struct {
	Attempt          AttemptRecord
	From, To         string
	WithdrawalStatus string
	Changed          bool
}

// Repository is the payouts persistence port (internal/adapters/postgres/payouts_repo.go).
type Repository interface {
	Eligibility(ctx context.Context, hostID string) (Eligibility, error)
	// RequestWithdrawal, in one transaction: locks bean_available, refuses a
	// second open withdrawal (ErrOpenWithdrawal) and beans > available
	// (ErrInsufficient), posts entry(withdrawalID), inserts the withdrawal
	// with the fund-account snapshot, and audits.
	RequestWithdrawal(ctx context.Context, hostID string, beans, amountPaise, feePaise int64, fundAccountID string, entry func(withdrawalID string) ledger.Entry) (Withdrawal, error)
	ListWithdrawals(ctx context.Context, hostID, cursor string, limit int) ([]Withdrawal, string, error)
	Withdrawal(ctx context.Context, id string) (WithdrawalRecord, bool, error)

	Beneficiary(ctx context.Context, hostID string) (BeneficiaryRecord, bool, error)
	// SaveBeneficiary replaces the host's payout method (review reset to pending).
	SaveBeneficiary(ctx context.Context, b BeneficiaryRecord, actor string) error
	// ApplyValidation stores a validation result for whichever host it belongs to.
	ApplyValidation(ctx context.Context, v Validation) (hostID string, found bool, err error)
	PendingValidations(ctx context.Context, limit int) ([]BeneficiaryRecord, error)
	// ReviewBeneficiary records finance's name-match decision. Approval
	// requires a completed validation with an active account.
	ReviewBeneficiary(ctx context.Context, hostID, staffID string, approve bool, note string) (BeneficiaryRecord, error)
	CountMethodChangesSince(ctx context.Context, hostID string, since time.Time) (int, error)
	HasOpenWithdrawal(ctx context.Context, hostID string) (bool, error)

	// StartAttempt, in one transaction: locks the withdrawal, requires its
	// status to be one of from, sets it to processing (recording the reviewer
	// on first approval), snapshots the fund account, inserts a 'creating'
	// attempt with a fresh idempotency key, and audits.
	StartAttempt(ctx context.Context, withdrawalID string, from []string, staffID, note, mode, fundAccountID, provider string) (AttemptRecord, error)
	// Release, in one transaction: locks the withdrawal, requires a status in
	// from and no live attempt, posts ledger.WithdrawalReleased, sets status
	// to, and audits.
	Release(ctx context.Context, withdrawalID string, from []string, to, actor, note string, at time.Time) (WithdrawalRecord, error)
	Attempt(ctx context.Context, id string) (AttemptRecord, bool, error)
	AttemptByProviderID(ctx context.Context, providerPayoutID string) (AttemptRecord, bool, error)
	LiveAttempt(ctx context.Context, withdrawalID string) (AttemptRecord, bool, error)
	// ApplyAttempt applies a provider payout snapshot to an attempt and its
	// withdrawal in one transaction (ledger entries keyed per attempt).
	// Stale or backwards snapshots are ignored.
	ApplyAttempt(ctx context.Context, attemptID string, pp ProviderPayout, actor string, at time.Time) (AttemptTransition, error)
	// OpenAttempts lists attempts not yet final (creating/queued/pending/processing).
	OpenAttempts(ctx context.Context, limit int) ([]AttemptRecord, error)
	// UTRInUse reports whether another attempt already carries this bank
	// reference (compared without case).
	UTRInUse(ctx context.Context, utr, exceptAttemptID string) (bool, error)

	AdminReadModel
	ReconStore
	WebhookInbox

	Audit(ctx context.Context, actor, action, target string, details map[string]any) error
}

// WebhookInbox: see purchases.WebhookInbox (shared table finance.webhook_events).
type WebhookInbox interface {
	BeginWebhook(ctx context.Context, provider, eventID, eventType, entityID string, payload []byte) (bool, error)
	FinishWebhook(ctx context.Context, provider, eventID, outcome, errText string) error
}

// ErrBadCursor: the cursor does not decode.
var ErrBadCursor = errors.New("payouts: invalid cursor")

// PageRequest is a parsed cursor page request.
type PageRequest struct {
	Cursor string
	Limit  int
}

// Page is the list envelope {items, next_cursor}.
type Page[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor,omitempty"`
}

func parsePage(r *http.Request) (PageRequest, error) {
	p := PageRequest{Cursor: r.URL.Query().Get("cursor"), Limit: 20}
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			return p, apperr.Validation(map[string]string{"limit": "must_be_1_to_100"})
		}
		p.Limit = n
	}
	return p, nil
}

func validationError(errs map[string]string) error { return apperr.Validation(errs) }
