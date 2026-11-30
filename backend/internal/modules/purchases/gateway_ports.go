package purchases

import (
	"context"
	"errors"
	"time"
)

// PaymentGateway is the provider-independent boundary for server-created
// checkout orders. Razorpay is the implementation
// (internal/adapters/razorpay); another gateway can replace it without
// changes to the ledger, the order tables or the HTTP contract.
//
// The secret never leaves the adapter: the app only receives PublicKey()
// and the provider order id.
type PaymentGateway interface {
	Name() string        // provider name stored with every row, e.g. "razorpay"
	Environment() string // "test" | "live", derived from the key
	PublicKey() string   // key id the checkout needs; never the secret

	CreateOrder(ctx context.Context, in GatewayCreateOrder) (GatewayRemoteOrder, error)
	// OrderPayments lists every payment attempt on a provider order.
	OrderPayments(ctx context.Context, providerOrderID string) ([]GatewayPayment, error)
	Payment(ctx context.Context, paymentID string) (GatewayPayment, error)
	// Capture captures an authorized payment for exactly amountPaise.
	Capture(ctx context.Context, paymentID string, amountPaise int64, currency string) (GatewayPayment, error)
	// Refund creates a refund. requestID is our id for the request; the
	// adapter stores it in the refund notes so a retried request can be
	// recognised with Refunds().
	Refund(ctx context.Context, paymentID string, amountPaise int64, requestID string, notes map[string]string) (GatewayRefund, error)
	Refunds(ctx context.Context, paymentID string) ([]GatewayRefund, error)
	Dispute(ctx context.Context, disputeID string) (GatewayDispute, error)
	// Payments lists payments created in [from, to), for reconciliation.
	Payments(ctx context.Context, from, to time.Time) ([]GatewayPayment, error)

	// VerifyCheckoutSignature checks the signature the checkout returns for
	// (provider order id, payment id). A valid signature proves the values
	// came from the provider, NOT that money was captured.
	VerifyCheckoutSignature(providerOrderID, paymentID, signature string) bool
	// VerifyWebhook checks the webhook signature over the raw body.
	VerifyWebhook(raw []byte, signature string) bool
}

// Gateway errors.
var (
	// ErrGatewayNotFound: the provider does not know the id.
	ErrGatewayNotFound = errors.New("gateway: not found")
	// ErrGatewayRejected: the provider refused the request (4xx). Retrying
	// the same request will fail the same way.
	ErrGatewayRejected = errors.New("gateway: request rejected")
)

type GatewayCreateOrder struct {
	Receipt     string // our order id (dsh_…)
	AmountPaise int64
	Currency    string
	Notes       map[string]string
}

type GatewayRemoteOrder struct {
	ID          string
	AmountPaise int64
	Currency    string
	Receipt     string
	Status      string // created | attempted | paid
}

// Payment statuses (Razorpay vocabulary, used as the neutral one).
const (
	PayCreated    = "created"
	PayAuthorized = "authorized"
	PayCaptured   = "captured"
	PayRefunded   = "refunded"
	PayFailed     = "failed"
)

type GatewayPayment struct {
	ID                  string
	OrderID             string // provider order id
	Status              string
	Method              string
	AmountPaise         int64
	Currency            string
	FeePaise            *int64 // set once captured
	TaxPaise            *int64
	AmountRefundedPaise int64
	Captured            bool
	ErrorCode           string
	ErrorReason         string
	CreatedAt           time.Time
	Notes               map[string]string
}

// Refund statuses.
const (
	RefundPending   = "pending"
	RefundProcessed = "processed"
	RefundFailed    = "failed"
)

type GatewayRefund struct {
	ID          string
	PaymentID   string
	AmountPaise int64
	Status      string
	CreatedAt   time.Time
	Notes       map[string]string
}

type GatewayDispute struct {
	ID          string
	PaymentID   string
	AmountPaise int64
	Status      string // open | under_review | won | lost | closed
	Phase       string
	ReasonCode  string
	RespondBy   *time.Time
}
