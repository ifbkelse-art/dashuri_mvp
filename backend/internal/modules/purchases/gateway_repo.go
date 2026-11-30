package purchases

import (
	"context"
	"time"
)

// GatewayOrderRecord is one commerce.gateway_orders row.
type GatewayOrderRecord struct {
	OrderID  string // our id, dsh_…
	Provider string
	// Channel: "play_user_choice" (Android, after the user picked the
	// alternative in Google Play's choice screen) or "web".
	Channel         string
	PlayToken       string // Google Play externalTransactionToken (play_user_choice)
	BillingState    string // userTaxAddress.administrativeArea for the Google report
	ProviderOrderID string
	UserID          string
	ProductID       string
	AmountPaise     int64
	Currency        string
	Diamonds        int64
	Environment     string
	State           string // created | credited | failed | expired
	PurchaseID      string
	PaidPaymentID   string
	FailureReason   string
	RefundedPaise   int64
	RefundState     string // none | partial | full
	DisputeState    string // none | open | won | lost | closed
	CreatedAt       time.Time
	ExpiresAt       time.Time
	CreditedAt      *time.Time
}

// Gateway order states.
const (
	OrderCreated  = "created"
	OrderCredited = "credited"
	OrderFailed   = "failed"
	OrderExpired  = "expired"
)

// RefundRecord is one commerce.gateway_refunds row.
type RefundRecord struct {
	ProviderRefundID  string    `json:"refund_id"`
	ProviderPaymentID string    `json:"payment_id"`
	OrderID           string    `json:"order_id"`
	AmountPaise       int64     `json:"amount_paise"`
	Status            string    `json:"status"`
	InitiatedBy       string    `json:"initiated_by"`
	Reason            *string   `json:"reason"`
	CreatedAt         time.Time `json:"created_at"`
}

// GatewayRepository persists provider facts for gateway orders.
type GatewayRepository interface {
	InsertGatewayOrder(ctx context.Context, o GatewayOrderRecord) error
	SetGatewayProviderOrder(ctx context.Context, orderID, providerOrderID string) error
	GatewayOrder(ctx context.Context, orderID string) (GatewayOrderRecord, bool, error)
	GatewayOrderByProviderID(ctx context.Context, providerOrderID string) (GatewayOrderRecord, bool, error)
	// GatewayOrderByPaymentID finds the order a recorded payment belongs to.
	GatewayOrderByPaymentID(ctx context.Context, paymentID string) (GatewayOrderRecord, bool, error)
	// SetGatewayOrderState moves an order that is still 'created' to state;
	// any other order is left unchanged.
	SetGatewayOrderState(ctx context.Context, orderID, state, reason string) error
	// OpenGatewayOrders lists 'created' orders, oldest first.
	OpenGatewayOrders(ctx context.Context, limit int) ([]GatewayOrderRecord, error)
	// GatewayOrdersBetween lists orders created in [from, to) (reconciliation).
	GatewayOrdersBetween(ctx context.Context, from, to time.Time, limit int) ([]GatewayOrderRecord, error)
	// CountGatewayOrdersSince counts orders the user created since t (abuse limit).
	CountGatewayOrdersSince(ctx context.Context, userID string, since time.Time) (int, error)

	// UpsertGatewayPayment stores the latest provider snapshot of a payment.
	UpsertGatewayPayment(ctx context.Context, provider, orderID string, p GatewayPayment) error
	GatewayPayments(ctx context.Context, orderID string) ([]GatewayPayment, error)
	// UpsertRefund stores a refund; initiatedBy/reason are kept from the
	// first write (a webhook never overwrites the staff member who asked).
	UpsertRefund(ctx context.Context, provider, orderID string, r GatewayRefund, initiatedBy, reason string) error
	Refunds(ctx context.Context, orderID string) ([]RefundRecord, error)
	// ApplyRefundTotals recomputes refunded_paise / refund_state from the
	// processed refunds and returns the new values.
	ApplyRefundTotals(ctx context.Context, orderID string) (refundedPaise int64, refundState string, err error)
	UpsertDispute(ctx context.Context, provider, orderID string, d GatewayDispute) error
	SetDisputeState(ctx context.Context, orderID, state string) error
}

// WebhookInbox is the verified-delivery log (finance.webhook_events).
type WebhookInbox interface {
	// BeginWebhook stores a verified delivery. process is false when the same
	// provider event was already applied or ignored (a retry or replay).
	BeginWebhook(ctx context.Context, provider, eventID, eventType, entityID string, payload []byte) (process bool, err error)
	FinishWebhook(ctx context.Context, provider, eventID, outcome, errText string) error
}

// Webhook outcomes.
const (
	WebhookApplied = "applied"
	WebhookIgnored = "ignored"
	WebhookError   = "error"
)

// PurchaseHistoryItem is one row of GET /v1/purchases/history.
type PurchaseHistoryItem struct {
	PurchaseId  string    `json:"purchase_id"`
	ProductId   string    `json:"product_id"`
	Diamonds    int64     `json:"diamonds"`
	PricePaise  *int64    `json:"price_paise"`
	Rail        string    `json:"rail"`
	State       string    `json:"state"` // credited | reversed | pending | rejected
	OrderId     *string   `json:"order_id"`
	CreatedAt   time.Time `json:"created_at"`
	RefundState *string   `json:"refund_state"`
}
