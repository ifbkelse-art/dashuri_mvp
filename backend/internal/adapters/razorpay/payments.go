package razorpay

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"dashuri/backend/internal/modules/purchases"
)

// Gateway implements purchases.PaymentGateway with Razorpay Payments.
type Gateway struct {
	core
	WebhookSecret string
}

var _ purchases.PaymentGateway = (*Gateway)(nil)

// NewGateway builds the Payments client. keySecret signs checkout responses;
// webhookSecret is the separate secret set on the dashboard webhook.
func NewGateway(keyID, keySecret, webhookSecret string, hc *http.Client) *Gateway {
	return &Gateway{core: newCore(keyID, keySecret, hc), WebhookSecret: webhookSecret}
}

func (g *Gateway) Name() string        { return "razorpay" }
func (g *Gateway) Environment() string { return ModeOf(g.KeyID) }
func (g *Gateway) PublicKey() string   { return g.KeyID }

func mapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case isNotFound(err):
		return fmt.Errorf("%w: %v", purchases.ErrGatewayNotFound, err)
	case isClientError(err):
		return fmt.Errorf("%w: %v", purchases.ErrGatewayRejected, err)
	}
	return err
}

type orderJSON struct {
	ID       string `json:"id"`
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	Receipt  string `json:"receipt"`
	Status   string `json:"status"`
}

// CreateOrder: POST /v1/orders. Amounts are integer paise.
func (g *Gateway) CreateOrder(ctx context.Context, in purchases.GatewayCreateOrder) (purchases.GatewayRemoteOrder, error) {
	body := map[string]any{
		"amount":   in.AmountPaise,
		"currency": in.Currency,
		"receipt":  in.Receipt,
	}
	if len(in.Notes) > 0 {
		body["notes"] = in.Notes
	}
	var o orderJSON
	if err := g.do(ctx, http.MethodPost, "/v1/orders", body, nil, &o); err != nil {
		return purchases.GatewayRemoteOrder{}, mapErr(err)
	}
	return purchases.GatewayRemoteOrder{ID: o.ID, AmountPaise: o.Amount, Currency: o.Currency, Receipt: o.Receipt, Status: o.Status}, nil
}

type paymentJSON struct {
	ID             string          `json:"id"`
	OrderID        *string         `json:"order_id"`
	Status         string          `json:"status"`
	Method         string          `json:"method"`
	Amount         int64           `json:"amount"`
	Currency       string          `json:"currency"`
	Fee            *int64          `json:"fee"`
	Tax            *int64          `json:"tax"`
	AmountRefunded int64           `json:"amount_refunded"`
	Captured       bool            `json:"captured"`
	ErrorCode      *string         `json:"error_code"`
	ErrorReason    *string         `json:"error_reason"`
	ErrorDesc      *string         `json:"error_description"`
	CreatedAt      int64           `json:"created_at"`
	Notes          json.RawMessage `json:"notes"`
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func (p paymentJSON) toPort() purchases.GatewayPayment {
	reason := str(p.ErrorReason)
	if reason == "" {
		reason = str(p.ErrorDesc)
	}
	return purchases.GatewayPayment{
		ID: p.ID, OrderID: str(p.OrderID), Status: p.Status, Method: p.Method, AmountPaise: p.Amount, Currency: p.Currency,
		FeePaise: p.Fee, TaxPaise: p.Tax, AmountRefundedPaise: p.AmountRefunded, Captured: p.Captured,
		ErrorCode: str(p.ErrorCode), ErrorReason: reason, CreatedAt: unix(p.CreatedAt), Notes: notes(p.Notes),
	}
}

type collection[T any] struct {
	Count int `json:"count"`
	Items []T `json:"items"`
}

// OrderPayments: GET /v1/orders/{id}/payments.
func (g *Gateway) OrderPayments(ctx context.Context, providerOrderID string) ([]purchases.GatewayPayment, error) {
	var c collection[paymentJSON]
	if err := g.do(ctx, http.MethodGet, "/v1/orders/"+url.PathEscape(providerOrderID)+"/payments", nil, nil, &c); err != nil {
		return nil, mapErr(err)
	}
	out := make([]purchases.GatewayPayment, 0, len(c.Items))
	for _, p := range c.Items {
		out = append(out, p.toPort())
	}
	return out, nil
}

// Payment: GET /v1/payments/{id}.
func (g *Gateway) Payment(ctx context.Context, paymentID string) (purchases.GatewayPayment, error) {
	var p paymentJSON
	if err := g.do(ctx, http.MethodGet, "/v1/payments/"+url.PathEscape(paymentID), nil, nil, &p); err != nil {
		return purchases.GatewayPayment{}, mapErr(err)
	}
	return p.toPort(), nil
}

// Capture: POST /v1/payments/{id}/capture.
func (g *Gateway) Capture(ctx context.Context, paymentID string, amountPaise int64, currency string) (purchases.GatewayPayment, error) {
	var p paymentJSON
	body := map[string]any{"amount": amountPaise, "currency": currency}
	if err := g.do(ctx, http.MethodPost, "/v1/payments/"+url.PathEscape(paymentID)+"/capture", body, nil, &p); err != nil {
		return purchases.GatewayPayment{}, mapErr(err)
	}
	return p.toPort(), nil
}

type refundJSON struct {
	ID        string          `json:"id"`
	PaymentID string          `json:"payment_id"`
	Amount    int64           `json:"amount"`
	Status    string          `json:"status"`
	CreatedAt int64           `json:"created_at"`
	Notes     json.RawMessage `json:"notes"`
}

func (r refundJSON) toPort() purchases.GatewayRefund {
	return purchases.GatewayRefund{ID: r.ID, PaymentID: r.PaymentID, AmountPaise: r.Amount, Status: r.Status,
		CreatedAt: unix(r.CreatedAt), Notes: notes(r.Notes)}
}

// RefundRequestNote is the notes key that carries our refund request id.
const RefundRequestNote = "dashuri_refund_request"

// Refund: POST /v1/payments/{id}/refund (normal speed). Razorpay has no
// idempotency header for refunds, so the request id goes into the notes and
// the service checks Refunds() before retrying.
func (g *Gateway) Refund(ctx context.Context, paymentID string, amountPaise int64, requestID string, n map[string]string) (purchases.GatewayRefund, error) {
	nn := map[string]string{RefundRequestNote: requestID}
	for k, v := range n {
		nn[k] = v
	}
	body := map[string]any{"amount": amountPaise, "speed": "normal", "receipt": requestID, "notes": nn}
	var r refundJSON
	if err := g.do(ctx, http.MethodPost, "/v1/payments/"+url.PathEscape(paymentID)+"/refund", body, nil, &r); err != nil {
		return purchases.GatewayRefund{}, mapErr(err)
	}
	return r.toPort(), nil
}

// Refunds: GET /v1/payments/{id}/refunds.
func (g *Gateway) Refunds(ctx context.Context, paymentID string) ([]purchases.GatewayRefund, error) {
	var c collection[refundJSON]
	if err := g.do(ctx, http.MethodGet, "/v1/payments/"+url.PathEscape(paymentID)+"/refunds?count=100", nil, nil, &c); err != nil {
		return nil, mapErr(err)
	}
	out := make([]purchases.GatewayRefund, 0, len(c.Items))
	for _, r := range c.Items {
		out = append(out, r.toPort())
	}
	return out, nil
}

type disputeJSON struct {
	ID             string `json:"id"`
	PaymentID      string `json:"payment_id"`
	Amount         int64  `json:"amount"`
	Status         string `json:"status"`
	Phase          string `json:"phase"`
	ReasonCode     string `json:"reason_code"`
	RespondBy      int64  `json:"respond_by"`
	AmountDeducted int64  `json:"amount_deducted"`
}

// Dispute: GET /v1/disputes/{id}.
func (g *Gateway) Dispute(ctx context.Context, disputeID string) (purchases.GatewayDispute, error) {
	var d disputeJSON
	if err := g.do(ctx, http.MethodGet, "/v1/disputes/"+url.PathEscape(disputeID), nil, nil, &d); err != nil {
		return purchases.GatewayDispute{}, mapErr(err)
	}
	out := purchases.GatewayDispute{ID: d.ID, PaymentID: d.PaymentID, AmountPaise: d.Amount, Status: d.Status, Phase: d.Phase, ReasonCode: d.ReasonCode}
	if t := unix(d.RespondBy); !t.IsZero() {
		out.RespondBy = &t
	}
	return out, nil
}

// MaxReconcilePayments bounds one reconciliation listing (100 per page).
const MaxReconcilePayments = 5000

// Payments: GET /v1/payments?from&to&count&skip, all pages up to MaxReconcilePayments.
func (g *Gateway) Payments(ctx context.Context, from, to time.Time) ([]purchases.GatewayPayment, error) {
	var out []purchases.GatewayPayment
	for skip := 0; skip < MaxReconcilePayments; skip += 100 {
		q := url.Values{}
		q.Set("from", strconv.FormatInt(from.Unix(), 10))
		q.Set("to", strconv.FormatInt(to.Unix(), 10))
		q.Set("count", "100")
		q.Set("skip", strconv.Itoa(skip))
		var c collection[paymentJSON]
		if err := g.do(ctx, http.MethodGet, "/v1/payments?"+q.Encode(), nil, nil, &c); err != nil {
			return out, mapErr(err)
		}
		for _, p := range c.Items {
			out = append(out, p.toPort())
		}
		if len(c.Items) < 100 {
			return out, nil
		}
	}
	return out, fmt.Errorf("razorpay: more than %d payments in the window; narrow it", MaxReconcilePayments)
}

// VerifyCheckoutSignature: hex(HMAC-SHA256(order_id + "|" + payment_id, key_secret)).
func (g *Gateway) VerifyCheckoutSignature(providerOrderID, paymentID, signature string) bool {
	if providerOrderID == "" || paymentID == "" {
		return false
	}
	return verifyHMAC(g.KeySecret, []byte(providerOrderID+"|"+paymentID), signature)
}

// VerifyWebhook: X-Razorpay-Signature = hex(HMAC-SHA256(raw body, webhook secret)).
func (g *Gateway) VerifyWebhook(raw []byte, signature string) bool {
	return verifyHMAC(g.WebhookSecret, raw, signature)
}
