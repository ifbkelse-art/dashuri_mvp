package purchases

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"dashuri/backend/internal/platform/apperr"
	"dashuri/backend/internal/platform/auth"
)

// Finance read models (staff only; see Routes). Read-only views over the
// provider tables; every money-moving action has its own audited endpoint.

type AdminOrderFilter struct {
	State     string // created | credited | failed | expired | refunded | disputed | "" (all)
	Channel   string // play_user_choice | web | "" (all)
	Reporting string // pending | retrying | reported | failed | overdue | "" (all)
	Query     string // order id, provider order id, payment id or user id
	Cursor    string
	Limit     int
}

// AdminOrderRow is one order in the finance payments list.
type AdminOrderRow struct {
	OrderId         string     `json:"order_id"`
	Provider        string     `json:"provider"`
	ProviderOrderId *string    `json:"provider_order_id"`
	UserId          string     `json:"user_id"`
	DisplayName     *string    `json:"display_name"`
	ProductId       string     `json:"product_id"`
	AmountPaise     int64      `json:"amount_paise"`
	Diamonds        int64      `json:"diamonds"`
	Environment     string     `json:"environment"`
	State           string     `json:"state"`
	FailureReason   *string    `json:"failure_reason"`
	PaidPaymentId   *string    `json:"paid_payment_id"`
	Method          *string    `json:"method"`
	FeePaise        *int64     `json:"fee_paise"`
	TaxPaise        *int64     `json:"tax_paise"`
	RefundedPaise   int64      `json:"refunded_paise"`
	RefundState     string     `json:"refund_state"`
	DisputeState    string     `json:"dispute_state"`
	CreatedAt       time.Time  `json:"created_at"`
	CreditedAt      *time.Time `json:"credited_at"`
	// Google Play user choice billing.
	Channel       string     `json:"channel"`
	BillingState  *string    `json:"billing_state"`
	ReportStatus  *string    `json:"report_status"` // null for web orders and unpaid orders
	ReportDueAt   *time.Time `json:"report_due_at"`
	ReportedAt    *time.Time `json:"reported_at"`
	ReportOverdue bool       `json:"report_overdue"`
}

// AdminAltReport is one Google Play alternative-billing report.
type AdminAltReport struct {
	Id                     string          `json:"id"`
	OrderId                string          `json:"order_id"`
	UserId                 *string         `json:"user_id,omitempty"`
	AmountPaise            *int64          `json:"amount_paise,omitempty"`
	Kind                   string          `json:"kind"`
	RefundId               *string         `json:"refund_id"`
	Status                 string          `json:"status"`
	Overdue                bool            `json:"overdue"`
	DueAt                  time.Time       `json:"due_at"`
	Attempts               int             `json:"attempts"`
	NextAttemptAt          time.Time       `json:"next_attempt_at"`
	LastError              *string         `json:"last_error"`
	GoogleTransactionState *string         `json:"google_transaction_state"`
	ReportedAt             *time.Time      `json:"reported_at"`
	Request                json.RawMessage `json:"request"`
	Response               json.RawMessage `json:"response,omitempty"`
	CreatedAt              time.Time       `json:"created_at"`
}

// AdminCreditRow is one Diamond credit on any provider (commerce.purchases).
type AdminCreditRow struct {
	PurchaseId       string     `json:"purchase_id"`
	Provider         string     `json:"provider"` // google_play | razorpay | cashfree
	UserId           string     `json:"user_id"`
	DisplayName      *string    `json:"display_name"`
	ProductId        string     `json:"product_id"`
	Diamonds         int64      `json:"diamonds"`
	PricePaise       *int64     `json:"price_paise"`
	State            string     `json:"state"`
	ProviderOrderId  *string    `json:"provider_order_id"` // GPA.… or order_…
	OrderId          *string    `json:"order_id"`          // dsh_… for gateway orders
	Channel          *string    `json:"channel"`
	ReportStatus     *string    `json:"report_status"`
	LedgerEntryId    *string    `json:"ledger_entry_id"`
	ReversedDiamonds *int64     `json:"reversed_diamonds"`
	CreatedAt        time.Time  `json:"created_at"`
	VerifiedAt       *time.Time `json:"verified_at"`
}

type AdminCreditFilter struct {
	Provider string
	Cursor   string
	Limit    int
}

type AdminPayment struct {
	PaymentId           string     `json:"payment_id"`
	Status              string     `json:"status"`
	Method              *string    `json:"method"`
	AmountPaise         int64      `json:"amount_paise"`
	FeePaise            *int64     `json:"fee_paise"`
	TaxPaise            *int64     `json:"tax_paise"`
	AmountRefundedPaise int64      `json:"amount_refunded_paise"`
	ErrorCode           *string    `json:"error_code"`
	ErrorReason         *string    `json:"error_reason"`
	CapturedAt          *time.Time `json:"captured_at"`
	LastSyncedAt        time.Time  `json:"last_synced_at"`
}

type AdminDispute struct {
	DisputeId   string     `json:"dispute_id"`
	PaymentId   string     `json:"payment_id"`
	AmountPaise int64      `json:"amount_paise"`
	Status      string     `json:"status"`
	Phase       *string    `json:"phase"`
	ReasonCode  *string    `json:"reason_code"`
	RespondBy   *time.Time `json:"respond_by"`
}

type AdminWebhookEvent struct {
	Id          int64           `json:"id"`
	Provider    string          `json:"provider"`
	EventId     string          `json:"event_id"`
	EventType   string          `json:"event_type"`
	EntityId    *string         `json:"entity_id"`
	ReceivedAt  time.Time       `json:"received_at"`
	ProcessedAt *time.Time      `json:"processed_at"`
	Outcome     *string         `json:"outcome"`
	Error       *string         `json:"error"`
	Attempts    int             `json:"attempts"`
	Payload     json.RawMessage `json:"payload,omitempty"`
}

type AdminAuditEvent struct {
	At      time.Time      `json:"at"`
	Actor   string         `json:"actor"`
	Action  string         `json:"action"`
	Target  *string        `json:"target"`
	Details map[string]any `json:"details"`
}

type AdminOrderDetail struct {
	Order    AdminOrderRow       `json:"order"`
	Payments []AdminPayment      `json:"payments"`
	Refunds  []RefundRecord      `json:"refunds"`
	Disputes []AdminDispute      `json:"disputes"`
	Webhooks []AdminWebhookEvent `json:"webhooks"`
	Audit    []AdminAuditEvent   `json:"audit"`
	Reports  []AdminAltReport    `json:"play_reports"`
	// LedgerEntryId is the purchase_credit entry, when credited.
	LedgerEntryId *string `json:"ledger_entry_id"`
}

// AdminReadModel backs the finance views (internal/adapters/postgres).
type AdminReadModel interface {
	AdminOrders(ctx context.Context, f AdminOrderFilter) ([]AdminOrderRow, string, error)
	AdminOrderDetail(ctx context.Context, orderID string) (AdminOrderDetail, bool, error)
	AdminAltReports(ctx context.Context, status string, limit int) ([]AdminAltReport, error)
	AdminCredits(ctx context.Context, f AdminCreditFilter) ([]AdminCreditRow, string, error)
}

func (s *Service) adminRepo() (AdminReadModel, error) {
	if s.deps.Repo == nil {
		return nil, errDB
	}
	m, ok := s.deps.Repo.(AdminReadModel)
	if !ok {
		return nil, errDB
	}
	return m, nil
}

// AdminListOrders: GET /v1/admin/finance/payments.
func (s *Service) AdminListOrders(ctx context.Context, f AdminOrderFilter) (Page[AdminOrderRow], error) {
	m, err := s.adminRepo()
	if err != nil {
		return Page[AdminOrderRow]{}, err
	}
	switch f.State {
	case "", OrderCreated, OrderCredited, OrderFailed, OrderExpired, "refunded", "disputed":
	default:
		return Page[AdminOrderRow]{}, apperr.Validation(map[string]string{"state": "unknown"})
	}
	switch f.Channel {
	case "", ChannelWeb, ChannelPlayUserChoice:
	default:
		return Page[AdminOrderRow]{}, apperr.Validation(map[string]string{"channel": "unknown"})
	}
	switch f.Reporting {
	case "", ReportPending, ReportRetrying, ReportReported, ReportFailed, "overdue":
	default:
		return Page[AdminOrderRow]{}, apperr.Validation(map[string]string{"reporting": "unknown"})
	}
	items, next, err := m.AdminOrders(ctx, f)
	if errors.Is(err, ErrBadCursor) {
		return Page[AdminOrderRow]{}, apperr.Validation(map[string]string{"cursor": "invalid"})
	}
	if err != nil {
		return Page[AdminOrderRow]{}, apperr.Internal(err)
	}
	if items == nil {
		items = []AdminOrderRow{}
	}
	out := Page[AdminOrderRow]{Items: items}
	if next != "" {
		out.NextCursor = &next
	}
	return out, nil
}

// AdminOrderDetail: GET /v1/admin/finance/payments/{orderId}.
func (s *Service) AdminOrderDetail(ctx context.Context, orderID string) (AdminOrderDetail, error) {
	m, err := s.adminRepo()
	if err != nil {
		return AdminOrderDetail{}, err
	}
	d, ok, err := m.AdminOrderDetail(ctx, orderID)
	if err != nil {
		return AdminOrderDetail{}, apperr.Internal(err)
	}
	if !ok {
		return AdminOrderDetail{}, apperr.NotFound("order")
	}
	return d, nil
}

// PurchaseHistory: GET /v1/purchases/history (own purchases, newest first).
func (s *Service) PurchaseHistory(ctx context.Context, p auth.Principal, cursor string, limit int) (Page[PurchaseHistoryItem], error) {
	if s.deps.Repo == nil {
		return Page[PurchaseHistoryItem]{}, errDB
	}
	items, next, err := s.deps.Repo.PurchaseHistory(ctx, p.UserID, cursor, limit)
	if errors.Is(err, ErrBadCursor) {
		return Page[PurchaseHistoryItem]{}, apperr.Validation(map[string]string{"cursor": "invalid"})
	}
	if err != nil {
		return Page[PurchaseHistoryItem]{}, apperr.Internal(err)
	}
	if items == nil {
		items = []PurchaseHistoryItem{}
	}
	out := Page[PurchaseHistoryItem]{Items: items}
	if next != "" {
		out.NextCursor = &next
	}
	return out, nil
}

// AdminListAltReports: GET /v1/admin/finance/play-reports?status=
// (pending | retrying | reported | failed | overdue | "" for all).
func (s *Service) AdminListAltReports(ctx context.Context, status string, limit int) ([]AdminAltReport, error) {
	m, err := s.adminRepo()
	if err != nil {
		return nil, err
	}
	switch status {
	case "", ReportPending, ReportRetrying, ReportReported, ReportFailed, "overdue":
	default:
		return nil, apperr.Validation(map[string]string{"status": "unknown"})
	}
	items, err := m.AdminAltReports(ctx, status, limit)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if items == nil {
		items = []AdminAltReport{}
	}
	return items, nil
}

// AdminListCredits: GET /v1/admin/finance/purchases?provider= — every Diamond
// credit, whichever provider was used.
func (s *Service) AdminListCredits(ctx context.Context, f AdminCreditFilter) (Page[AdminCreditRow], error) {
	m, err := s.adminRepo()
	if err != nil {
		return Page[AdminCreditRow]{}, err
	}
	switch f.Provider {
	case "", railPlay, railRazorpay, railCashfree:
	default:
		return Page[AdminCreditRow]{}, apperr.Validation(map[string]string{"provider": "unknown"})
	}
	items, next, err := m.AdminCredits(ctx, f)
	if errors.Is(err, ErrBadCursor) {
		return Page[AdminCreditRow]{}, apperr.Validation(map[string]string{"cursor": "invalid"})
	}
	if err != nil {
		return Page[AdminCreditRow]{}, apperr.Internal(err)
	}
	if items == nil {
		items = []AdminCreditRow{}
	}
	out := Page[AdminCreditRow]{Items: items}
	if next != "" {
		out.NextCursor = &next
	}
	return out, nil
}
