package purchases

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"dashuri/backend/internal/modules/ledger"
	"dashuri/backend/internal/platform/apperr"
	"dashuri/backend/internal/platform/auth"
)

// Gateway (Razorpay) purchase flow.
//
//  1. POST /v1/purchases/orders: the server takes the price from
//     economy.diamond_packages, stores the order, creates the provider order
//     with the secret key, and returns only the provider order id and the
//     public key id.
//  2. The app opens the provider checkout.
//  3. POST /v1/purchases/orders/{id}/verify: the server checks the
//     checkout signature, then fetches the order's payments from the
//     provider. Only a payment the provider reports as captured, for exactly
//     the order amount in INR, credits Diamonds (an authorized payment of the
//     exact amount is captured first).
//  4. Webhooks and the poll job run the same sync, so a closed app or a lost
//     webhook still credits; the credit runs once per order (ledger key
//     purchase_credit:razorpay:<order id>, row lock on the order).

// GatewayTokenHash is commerce.purchases.purchase_token_hash for an order.
func GatewayTokenHash(provider, orderID string) string { return SHA256Hex(provider + ":" + orderID) }

func (s *Service) gatewayReady() error {
	if !s.deps.GatewayEnabled {
		return ErrRailDisabled
	}
	if s.deps.Gateway == nil {
		return ErrGatewayNotConfigured
	}
	if s.deps.Repo == nil {
		return errDB
	}
	return nil
}

// directCheckoutOn: Razorpay orders without a Play token are allowed and the
// gateway can create them.
func (s *Service) directCheckoutOn() bool {
	return s.deps.WebCheckout && s.deps.GatewayEnabled && s.deps.Gateway != nil
}

func (s *Service) provider() string { return s.deps.Gateway.Name() }

func (s *Service) wireGatewayOrder(o GatewayOrderRecord) GatewayOrder {
	out := GatewayOrder{
		OrderId: o.OrderID, Provider: o.Provider, ProviderOrderId: o.ProviderOrderID, ProductId: o.ProductID,
		AmountPaise: o.AmountPaise, Currency: o.Currency, Diamonds: o.Diamonds, Environment: o.Environment,
		State: o.State, RefundState: o.RefundState, Channel: o.Channel, CheckoutName: s.deps.CheckoutName,
		Description: fmt.Sprintf("%d Diamonds", o.Diamonds),
	}
	if s.deps.Gateway != nil {
		out.KeyId = s.deps.Gateway.PublicKey()
	}
	if o.State == OrderCredited {
		out.DiamondsCredited = o.Diamonds
	}
	return out
}

// CreateGatewayOrder: POST /v1/purchases/orders.
func (s *Service) CreateGatewayOrder(ctx context.Context, p auth.Principal, in CreateGatewayOrderRequest) (GatewayOrder, error) {
	if err := purchaseAllowed(p); err != nil {
		return GatewayOrder{}, err
	}
	if err := s.gatewayReady(); err != nil {
		return GatewayOrder{}, err
	}
	channel := in.Channel
	if channel == "" {
		channel = ChannelWeb
	}
	switch channel {
	case ChannelPlayUserChoice:
		// Razorpay inside the Play app only through Google Play's user choice
		// billing: the token proves Play showed the choice screen and the
		// user picked the alternative.
		if !s.deps.AltBillingEnabled {
			return GatewayOrder{}, apperr.Unavailable("alt_billing_disabled", "alternative billing is not enabled")
		}
	default:
		// RAZORPAY_WEB_CHECKOUT_ENABLED=false is the Google Play Billing-only
		// mode: no new direct Razorpay order from any client (website, any
		// app build, or a hand-made request). RAZORPAY_ENABLED stays true so
		// orders created before the switch still verify, credit, refund and
		// reconcile. The code is kept stable for the website and older apps.
		if !s.deps.WebCheckout {
			return GatewayOrder{}, apperr.BusinessRule("alternative_billing_required",
				"direct payments are switched off; buy Diamonds in the Dashuri Android app with Google Play")
		}
	}
	pkg, err := s.pkg(ctx, in.ProductId)
	if err != nil {
		return GatewayOrder{}, err
	}
	if pkg.PricePaise <= 0 {
		return GatewayOrder{}, apperr.BusinessRule("product_unknown", "product has no price")
	}
	diamonds := pkg.Diamonds
	if channel == ChannelWeb {
		diamonds = pkg.DirectDiamonds
	}
	now := s.deps.Clock.Now()
	n, err := s.deps.Repo.CountGatewayOrdersSince(ctx, p.UserID, now.Add(-time.Hour))
	if err != nil {
		return GatewayOrder{}, apperr.Internal(err)
	}
	if n >= s.deps.MaxOrdersPerHour {
		return GatewayOrder{}, &apperr.Error{Kind: apperr.KindRateLimited, Code: "too_many_orders", Detail: "too many checkout attempts; try again later"}
	}
	rec := GatewayOrderRecord{
		OrderID: newOrderID(), Provider: s.provider(), UserID: p.UserID, ProductID: pkg.ProductID,
		AmountPaise: pkg.PricePaise, Currency: "INR", Diamonds: diamonds, Environment: s.deps.Gateway.Environment(),
		State: OrderCreated, RefundState: "none", DisputeState: "none", CreatedAt: now, ExpiresAt: now.Add(s.deps.GatewayOrderTTL),
		Channel: channel,
	}
	if channel == ChannelPlayUserChoice {
		rec.PlayToken, rec.BillingState = in.ExternalTransactionToken, in.BillingState
	}
	if err := s.deps.Repo.InsertGatewayOrder(ctx, rec); err != nil {
		if errors.Is(err, ErrTokenUsed) {
			return GatewayOrder{}, apperr.BusinessRule("external_transaction_token_used", "this payment choice was already used; start the purchase again")
		}
		return GatewayOrder{}, apperr.Internal(err)
	}
	remote, err := s.deps.Gateway.CreateOrder(ctx, GatewayCreateOrder{
		Receipt: rec.OrderID, AmountPaise: rec.AmountPaise, Currency: rec.Currency,
		// No personal data in provider notes: our ids are enough to reconcile.
		Notes: map[string]string{"dashuri_order_id": rec.OrderID, "product_id": rec.ProductID, "channel": rec.Channel},
	})
	if err != nil {
		slog.ErrorContext(ctx, "gateway create order failed", "order_id", rec.OrderID, "provider", rec.Provider, "err", err)
		_ = s.deps.Repo.SetGatewayOrderState(ctx, rec.OrderID, OrderFailed, "create_failed")
		return GatewayOrder{}, apperr.Unavailable("gateway_unavailable", "the payment provider could not create the order; retry")
	}
	if remote.ID == "" || remote.AmountPaise != rec.AmountPaise || remote.Currency != rec.Currency || (remote.Receipt != "" && remote.Receipt != rec.OrderID) {
		_ = s.deps.Repo.SetGatewayOrderState(ctx, rec.OrderID, OrderFailed, "create_mismatch")
		s.audit(ctx, "provider:"+rec.Provider, "gateway.create_mismatch", rec.OrderID, map[string]any{
			"expected_paise": rec.AmountPaise, "reported_paise": remote.AmountPaise, "currency": remote.Currency})
		return GatewayOrder{}, apperr.Unavailable("gateway_unavailable", "the payment provider returned an unexpected order")
	}
	if err := s.deps.Repo.SetGatewayProviderOrder(ctx, rec.OrderID, remote.ID); err != nil {
		return GatewayOrder{}, apperr.Internal(err)
	}
	rec.ProviderOrderID = remote.ID
	out := s.wireGatewayOrder(rec)
	phone, perr := s.deps.Repo.CustomerPhone(ctx, p.UserID)
	if perr == nil {
		out.Contact = CheckoutContact(phone)
	}
	return out, nil
}

// CheckoutContact turns a stored phone into +91XXXXXXXXXX for Razorpay's
// prefill; "" when it does not look like an Indian mobile number.
func CheckoutContact(phone string) string {
	d := CashfreePhone(phone)
	if len(d) != 10 {
		return ""
	}
	return "+91" + d
}

func (s *Service) ownedOrder(ctx context.Context, p auth.Principal, orderID string) (GatewayOrderRecord, error) {
	rec, ok, err := s.deps.Repo.GatewayOrder(ctx, orderID)
	if err != nil {
		return rec, apperr.Internal(err)
	}
	if !ok || rec.UserID != p.UserID {
		return rec, apperr.NotFound("order")
	}
	return rec, nil
}

// VerifyGatewayPayment: POST /v1/purchases/orders/{orderId}/verify.
// The checkout's success callback is only a hint: the signature proves the ids
// came from the provider, and the credit still requires the provider to report
// a captured payment of the exact amount.
func (s *Service) VerifyGatewayPayment(ctx context.Context, p auth.Principal, orderID string, in VerifyGatewayPaymentRequest) (GatewayOrder, error) {
	if err := s.gatewayReady(); err != nil {
		return GatewayOrder{}, err
	}
	rec, err := s.ownedOrder(ctx, p, orderID)
	if err != nil {
		return GatewayOrder{}, err
	}
	if rec.ProviderOrderID == "" || in.ProviderOrderId != rec.ProviderOrderID {
		return GatewayOrder{}, apperr.BusinessRule("order_mismatch", "the payment does not belong to this order")
	}
	if !s.deps.Gateway.VerifyCheckoutSignature(rec.ProviderOrderID, in.ProviderPaymentId, in.ProviderSignature) {
		s.audit(ctx, p.UserID, "gateway.checkout_signature_invalid", rec.OrderID, map[string]any{"payment_id": in.ProviderPaymentId})
		return GatewayOrder{}, apperr.BusinessRule("signature_invalid", "the payment could not be verified")
	}
	if rec.State != OrderCredited {
		if err := s.syncGatewayOrder(ctx, rec); err != nil {
			slog.WarnContext(ctx, "gateway verify sync failed", "order_id", rec.OrderID, "err", err)
			return GatewayOrder{}, apperr.Unavailable("gateway_unavailable", "the payment provider could not be reached; your payment is safe, check again shortly")
		}
		if rec, err = s.ownedOrder(ctx, p, orderID); err != nil {
			return GatewayOrder{}, err
		}
	}
	return s.wireGatewayOrder(rec), nil
}

// GetGatewayOrder: GET /v1/purchases/orders/{orderId} (owner only).
// An open order is re-checked with the provider first.
func (s *Service) GetGatewayOrder(ctx context.Context, p auth.Principal, orderID string) (GatewayOrder, error) {
	if err := s.gatewayReady(); err != nil {
		return GatewayOrder{}, err
	}
	rec, err := s.ownedOrder(ctx, p, orderID)
	if err != nil {
		return GatewayOrder{}, err
	}
	if rec.State == OrderCreated {
		if err := s.syncGatewayOrder(ctx, rec); err != nil {
			slog.WarnContext(ctx, "gateway re-check failed", "order_id", orderID, "err", err)
		}
		if rec, err = s.ownedOrder(ctx, p, orderID); err != nil {
			return GatewayOrder{}, err
		}
	}
	return s.wireGatewayOrder(rec), nil
}

func paid(p GatewayPayment) bool {
	// A refunded payment was captured first; it still proves the order was paid.
	return p.Status == PayCaptured || (p.Status == PayRefunded && p.Captured)
}

// syncGatewayOrder pulls every payment of the order from the provider,
// stores the snapshots, captures an exact-amount authorized payment, and
// credits once if an exact-amount captured payment exists.
func (s *Service) syncGatewayOrder(ctx context.Context, rec GatewayOrderRecord) error {
	if rec.ProviderOrderID == "" {
		return nil
	}
	pays, err := s.deps.Gateway.OrderPayments(ctx, rec.ProviderOrderID)
	if err != nil {
		return err
	}
	exact := func(p GatewayPayment) bool {
		return p.AmountPaise == rec.AmountPaise && p.Currency == rec.Currency && (p.OrderID == "" || p.OrderID == rec.ProviderOrderID)
	}
	var captured []GatewayPayment
	var authorized *GatewayPayment
	for i := range pays {
		p := pays[i]
		if err := s.deps.Repo.UpsertGatewayPayment(ctx, rec.Provider, rec.OrderID, p); err != nil {
			return err
		}
		if paid(p) {
			captured = append(captured, p)
		} else if p.Status == PayAuthorized && exact(p) && authorized == nil {
			authorized = &p
		}
	}
	// Auto-capture fallback: if the account is not set to capture
	// automatically, an exact-amount authorization is captured here, so the
	// customer is never charged without Diamonds.
	if len(captured) == 0 && authorized != nil && rec.State != OrderFailed {
		cp, err := s.deps.Gateway.Capture(ctx, authorized.ID, rec.AmountPaise, rec.Currency)
		if err != nil {
			// Another path may have captured it; the next sync will see it.
			slog.WarnContext(ctx, "gateway capture failed", "order_id", rec.OrderID, "payment_id", authorized.ID, "err", err)
		} else {
			if err := s.deps.Repo.UpsertGatewayPayment(ctx, rec.Provider, rec.OrderID, cp); err != nil {
				return err
			}
			if paid(cp) {
				captured = append(captured, cp)
			}
		}
	}
	if len(captured) == 0 {
		return nil
	}
	var good *GatewayPayment
	for i := range captured {
		if exact(captured[i]) {
			good = &captured[i]
			break
		}
	}
	if good == nil {
		if rec.State == OrderCreated {
			if err := s.deps.Repo.SetGatewayOrderState(ctx, rec.OrderID, OrderFailed, "amount_mismatch"); err != nil {
				return err
			}
			s.audit(ctx, "provider:"+rec.Provider, "gateway.amount_mismatch", rec.OrderID, map[string]any{
				"expected_paise": rec.AmountPaise, "reported_paise": captured[0].AmountPaise, "currency": captured[0].Currency,
				"payment_id": captured[0].ID})
		}
		return nil
	}
	if len(captured) > 1 {
		ids := make([]string, 0, len(captured))
		for _, c := range captured {
			ids = append(ids, c.ID)
		}
		// One order is credited once; extra captures must be refunded by finance.
		s.audit(ctx, "provider:"+rec.Provider, "gateway.multiple_captures", rec.OrderID, map[string]any{"payment_ids": ids})
	}
	return s.creditGateway(ctx, rec, *good)
}

func (s *Service) creditGateway(ctx context.Context, rec GatewayOrderRecord, pay GatewayPayment) error {
	now := s.deps.Clock.Now()
	var report *AltBillingReport
	if rec.Channel == ChannelPlayUserChoice {
		r, err := s.transactionReport(rec, pay, now)
		if err != nil {
			return err
		}
		report = &r
	}
	got, replayed, err := s.deps.Repo.CreditPurchase(ctx, Credit{
		AltReport: report,
		UserID:    rec.UserID, ProductID: rec.ProductID, TokenHash: GatewayTokenHash(rec.Provider, rec.OrderID),
		OrderID: rec.ProviderOrderID, Diamonds: rec.Diamonds, Rail: rec.Provider, XP: s.deps.Rules.XP(rec.Diamonds, 0),
		PricePaise: rec.AmountPaise, PriceSource: "gateway_order",
		GatewayOrderID: rec.OrderID, GatewayPaymentID: pay.ID,
		Entry: func(purchaseID string) ledger.Entry {
			return ledger.PurchaseCredit(rec.UserID, purchaseID, rec.Provider+":"+rec.OrderID, rec.Diamonds, s.deps.Rules.Version, now)
		},
	})
	if errors.Is(err, ErrNotCreditable) {
		// The customer paid for an order we had already closed: no Diamonds.
		// Finance must credit or refund it (audit P1-2: ERROR → email alert).
		slog.ErrorContext(ctx, "gateway payment after order closed: credit or refund by hand",
			"order_id", rec.OrderID, "provider", rec.Provider, "payment_id", pay.ID, "state", rec.State)
		s.audit(ctx, "provider:"+rec.Provider, "gateway.paid_after_final", rec.OrderID, map[string]any{"state": rec.State, "payment_id": pay.ID})
		return nil
	}
	if err != nil {
		return err
	}
	if !replayed {
		s.audit(ctx, "provider:"+rec.Provider, "purchase.credited", got.ID, map[string]any{
			"order_id": rec.OrderID, "payment_id": pay.ID, "diamonds": rec.Diamonds, "amount_paise": rec.AmountPaise,
			"channel": rec.Channel})
		s.walletUpdated(ctx, rec.UserID)
		if report != nil {
			// Report at once; the reporting job retries anything left.
			s.reportSoon(ctx)
		}
	}
	return nil
}

// ---------------------------------------------------------------- refunds

// syncRefunds stores every refund of a payment, recomputes the order's
// refunded total and, once the whole amount is refunded, reverses the
// purchase (unspent Diamonds only). Partial refunds never move Diamonds
// automatically: they are audited for finance review.
func (s *Service) syncRefunds(ctx context.Context, rec GatewayOrderRecord, paymentID string) error {
	refunds, err := s.deps.Gateway.Refunds(ctx, paymentID)
	if err != nil {
		return err
	}
	if p, err := s.deps.Gateway.Payment(ctx, paymentID); err == nil {
		if err := s.deps.Repo.UpsertGatewayPayment(ctx, rec.Provider, rec.OrderID, p); err != nil {
			return err
		}
	} else {
		return err
	}
	for _, r := range refunds {
		if err := s.deps.Repo.UpsertRefund(ctx, rec.Provider, rec.OrderID, r, "provider", ""); err != nil {
			return err
		}
		if r.Status == RefundProcessed && rec.Channel == ChannelPlayUserChoice && rec.State == OrderCredited {
			if err := s.enqueueRefundReport(ctx, rec, r.ID, r.AmountPaise); err != nil {
				return err
			}
		}
	}
	before := rec.RefundState
	_, state, err := s.deps.Repo.ApplyRefundTotals(ctx, rec.OrderID)
	if err != nil {
		return err
	}
	switch {
	case state == "full" && rec.PurchaseID != "":
		if _, err := s.reverse(ctx, GatewayTokenHash(rec.Provider, rec.OrderID), "refund", s.deps.Clock.Now(), "provider:"+rec.Provider); err != nil {
			return err
		}
	case state == "partial" && before != "partial":
		s.audit(ctx, "provider:"+rec.Provider, "gateway.partial_refund_review", rec.OrderID, map[string]any{"payment_id": paymentID})
	}
	return nil
}

// RefundGatewayOrder: POST /v1/admin/finance/payments/{orderId}/refunds
// (finance role). amountPaise 0 refunds the whole remaining amount. The ledger
// changes only when the provider reports the refund processed.
func (s *Service) RefundGatewayOrder(ctx context.Context, staff auth.Principal, orderID string, in RefundRequest) (RefundRecord, error) {
	if err := s.gatewayReady(); err != nil {
		return RefundRecord{}, err
	}
	rec, ok, err := s.deps.Repo.GatewayOrder(ctx, orderID)
	if err != nil {
		return RefundRecord{}, apperr.Internal(err)
	}
	if !ok {
		return RefundRecord{}, apperr.NotFound("order")
	}
	if rec.State != OrderCredited || rec.PaidPaymentID == "" {
		return RefundRecord{}, apperr.BusinessRule("order_not_refundable", "only a paid and credited order can be refunded")
	}
	if rec.UserID == staff.UserID {
		return RefundRecord{}, apperr.Forbidden("own_order", "staff cannot refund their own purchase")
	}
	existing, err := s.deps.Repo.Refunds(ctx, orderID)
	if err != nil {
		return RefundRecord{}, apperr.Internal(err)
	}
	// Ask the provider first. A refund whose response was lost (timeout), or
	// one made from the provider dashboard, exists there but not here: sending
	// another would refund the customer twice. Record it and stop so finance
	// sees the real state before deciding again.
	remote, err := s.deps.Gateway.Refunds(ctx, rec.PaidPaymentID)
	if err != nil {
		slog.ErrorContext(ctx, "gateway refunds read failed", "order_id", orderID, "err", err)
		return RefundRecord{}, apperr.Unavailable("gateway_unavailable", "the payment provider could not be reached; no refund was sent")
	}
	known := make(map[string]bool, len(existing))
	for _, r := range existing {
		known[r.ProviderRefundID] = true
	}
	var unknown []string
	for _, r := range remote {
		if !known[r.ID] {
			unknown = append(unknown, r.ID)
		}
	}
	if len(unknown) > 0 {
		if err := s.syncRefunds(ctx, rec, rec.PaidPaymentID); err != nil {
			slog.WarnContext(ctx, "refund sync failed", "order_id", orderID, "err", err)
		}
		s.audit(ctx, staff.UserID, "gateway.refund_found_at_provider", rec.OrderID, map[string]any{"refund_ids": unknown})
		return RefundRecord{}, apperr.Conflict("refund_found_at_provider",
			"the payment provider already has a refund for this order that was not recorded here; it is recorded now, review the order before refunding again")
	}
	var committed int64
	for _, r := range existing {
		if r.Status != RefundFailed {
			committed += r.AmountPaise
		}
	}
	remaining := rec.AmountPaise - committed
	amount := in.AmountPaise
	if amount == 0 {
		amount = remaining
	}
	if amount <= 0 || amount > remaining {
		return RefundRecord{}, apperr.BusinessRule("refund_exceeds_remaining", fmt.Sprintf("at most %d paise can still be refunded", max(remaining, 0)))
	}
	requestID := "rf_" + newOrderID()[4:]
	r, err := s.deps.Gateway.Refund(ctx, rec.PaidPaymentID, amount, requestID, map[string]string{"dashuri_order_id": rec.OrderID})
	if err != nil {
		slog.ErrorContext(ctx, "gateway refund failed", "order_id", orderID, "err", err)
		if errors.Is(err, ErrGatewayRejected) {
			return RefundRecord{}, apperr.BusinessRule("refund_rejected", "the payment provider refused the refund")
		}
		return RefundRecord{}, apperr.Unavailable("gateway_unavailable", "the payment provider could not be reached; check the order before retrying")
	}
	if err := s.deps.Repo.UpsertRefund(ctx, rec.Provider, rec.OrderID, r, staff.UserID, in.Reason); err != nil {
		return RefundRecord{}, apperr.Internal(err)
	}
	s.audit(ctx, staff.UserID, "gateway.refund_requested", rec.OrderID, map[string]any{
		"refund_id": r.ID, "amount_paise": amount, "reason": in.Reason, "status": r.Status})
	if err := s.syncRefunds(ctx, rec, rec.PaidPaymentID); err != nil {
		slog.WarnContext(ctx, "refund sync failed; webhook or reconciliation will apply it", "order_id", orderID, "err", err)
	}
	reason := in.Reason
	return RefundRecord{ProviderRefundID: r.ID, ProviderPaymentID: r.PaymentID, OrderID: rec.OrderID, AmountPaise: r.AmountPaise,
		Status: r.Status, InitiatedBy: staff.UserID, Reason: &reason, CreatedAt: s.deps.Clock.Now()}, nil
}

// SyncGatewayOrder: POST /v1/admin/finance/payments/{orderId}/sync (finance):
// re-reads payments and refunds from the provider.
func (s *Service) SyncGatewayOrder(ctx context.Context, staff auth.Principal, orderID string) (GatewayOrder, error) {
	if err := s.gatewayReady(); err != nil {
		return GatewayOrder{}, err
	}
	rec, ok, err := s.deps.Repo.GatewayOrder(ctx, orderID)
	if err != nil {
		return GatewayOrder{}, apperr.Internal(err)
	}
	if !ok {
		return GatewayOrder{}, apperr.NotFound("order")
	}
	if err := s.syncGatewayOrder(ctx, rec); err != nil {
		return GatewayOrder{}, apperr.Unavailable("gateway_unavailable", "the payment provider could not be reached")
	}
	if rec, _, err = s.deps.Repo.GatewayOrder(ctx, orderID); err != nil {
		return GatewayOrder{}, apperr.Internal(err)
	}
	if rec.PaidPaymentID != "" {
		if err := s.syncRefunds(ctx, rec, rec.PaidPaymentID); err != nil {
			return GatewayOrder{}, apperr.Unavailable("gateway_unavailable", "the payment provider could not be reached")
		}
		rec, _, _ = s.deps.Repo.GatewayOrder(ctx, orderID)
	}
	s.audit(ctx, staff.UserID, "gateway.order_synced", orderID, map[string]any{"state": rec.State})
	return s.wireGatewayOrder(rec), nil
}

// ---------------------------------------------------------------- webhooks

type gatewayEvent struct {
	Event     string `json:"event"`
	AccountID string `json:"account_id"`
	CreatedAt int64  `json:"created_at"`
	Payload   struct {
		Payment *struct {
			Entity struct {
				ID      string  `json:"id"`
				OrderID *string `json:"order_id"`
			} `json:"entity"`
		} `json:"payment"`
		Order *struct {
			Entity struct {
				ID string `json:"id"`
			} `json:"entity"`
		} `json:"order"`
		Refund *struct {
			Entity struct {
				ID        string `json:"id"`
				PaymentID string `json:"payment_id"`
			} `json:"entity"`
		} `json:"refund"`
		Dispute *struct {
			Entity struct {
				ID        string `json:"id"`
				PaymentID string `json:"payment_id"`
			} `json:"entity"`
		} `json:"dispute"`
	} `json:"payload"`
}

func (e gatewayEvent) entityID() string {
	p := e.Payload
	switch {
	case p.Dispute != nil:
		return p.Dispute.Entity.ID
	case p.Refund != nil:
		return p.Refund.Entity.ID
	case p.Payment != nil:
		return p.Payment.Entity.ID
	case p.Order != nil:
		return p.Order.Entity.ID
	}
	return ""
}

// GatewayWebhook: POST /v1/webhooks/razorpay.
//   - Signature: X-Razorpay-Signature over the raw body (constant time);
//     unsigned or mis-signed deliveries are rejected and never stored.
//   - Replay / retry: the provider event id (X-Razorpay-Event-Id) is unique in
//     finance.webhook_events; an applied or ignored event is not processed again.
//   - The payload is never trusted for money: every event triggers a
//     re-fetch from the provider API, and every effect is idempotent.
//   - A processing error returns 503 so the provider retries.
func (s *Service) GatewayWebhook(ctx context.Context, raw []byte, headers map[string]string) error {
	if err := s.gatewayReady(); err != nil {
		return err
	}
	if !s.deps.Gateway.VerifyWebhook(raw, headers["X-Razorpay-Signature"]) {
		slog.WarnContext(ctx, "gateway webhook signature rejected")
		return apperr.Unauthenticated("invalid webhook signature")
	}
	var ev gatewayEvent
	if err := json.Unmarshal(raw, &ev); err != nil || ev.Event == "" {
		return apperr.Validation(map[string]string{"body": "invalid_json"})
	}
	eventID := strings.TrimSpace(headers["X-Razorpay-Event-Id"])
	if eventID == "" {
		eventID = "sha256:" + SHA256Hex(string(raw))
	}
	prov := s.provider()
	process, err := s.deps.Repo.BeginWebhook(ctx, prov, eventID, ev.Event, ev.entityID(), raw)
	if err != nil {
		return apperr.Internal(err)
	}
	if !process {
		return nil
	}
	outcome, perr := s.applyGatewayEvent(ctx, ev)
	errText := ""
	if perr != nil {
		outcome, errText = WebhookError, perr.Error()
	}
	if err := s.deps.Repo.FinishWebhook(ctx, prov, eventID, outcome, errText); err != nil {
		return apperr.Internal(err)
	}
	if perr != nil {
		slog.ErrorContext(ctx, "gateway webhook processing failed", "event", ev.Event, "event_id", eventID, "err", perr)
		return apperr.Unavailable("webhook_processing_failed", "event could not be processed; retry")
	}
	return nil
}

func (s *Service) applyGatewayEvent(ctx context.Context, ev gatewayEvent) (string, error) {
	switch {
	case strings.HasPrefix(ev.Event, "payment.dispute."):
		if ev.Payload.Dispute == nil {
			return WebhookIgnored, nil
		}
		return s.applyDispute(ctx, ev.Payload.Dispute.Entity.ID)
	case strings.HasPrefix(ev.Event, "refund."):
		if ev.Payload.Refund == nil {
			return WebhookIgnored, nil
		}
		rec, ok, err := s.orderForPayment(ctx, ev.Payload.Refund.Entity.PaymentID)
		if err != nil || !ok {
			return WebhookIgnored, err
		}
		return WebhookApplied, s.syncRefunds(ctx, rec, ev.Payload.Refund.Entity.PaymentID)
	case ev.Event == "payment.authorized", ev.Event == "payment.captured", ev.Event == "payment.failed", ev.Event == "order.paid":
		providerOrderID := ""
		if ev.Payload.Payment != nil && ev.Payload.Payment.Entity.OrderID != nil {
			providerOrderID = *ev.Payload.Payment.Entity.OrderID
		}
		if providerOrderID == "" && ev.Payload.Order != nil {
			providerOrderID = ev.Payload.Order.Entity.ID
		}
		if providerOrderID == "" {
			return WebhookIgnored, nil // e.g. a payment link or another integration on the same account
		}
		rec, ok, err := s.deps.Repo.GatewayOrderByProviderID(ctx, providerOrderID)
		if err != nil {
			return "", err
		}
		if !ok {
			return WebhookIgnored, nil
		}
		return WebhookApplied, s.syncGatewayOrder(ctx, rec)
	}
	return WebhookIgnored, nil
}

// orderForPayment finds our order for a provider payment id: from the stored
// snapshot, else by asking the provider which order the payment belongs to.
func (s *Service) orderForPayment(ctx context.Context, paymentID string) (GatewayOrderRecord, bool, error) {
	if paymentID == "" {
		return GatewayOrderRecord{}, false, nil
	}
	rec, ok, err := s.deps.Repo.GatewayOrderByPaymentID(ctx, paymentID)
	if err != nil || ok {
		return rec, ok, err
	}
	p, err := s.deps.Gateway.Payment(ctx, paymentID)
	if errors.Is(err, ErrGatewayNotFound) {
		return rec, false, nil
	}
	if err != nil {
		return rec, false, err
	}
	if p.OrderID == "" {
		return rec, false, nil
	}
	return s.deps.Repo.GatewayOrderByProviderID(ctx, p.OrderID)
}

// applyDispute stores the provider's view of a chargeback. A lost dispute
// reverses the purchase (unspent Diamonds only, shortfall audited).
func (s *Service) applyDispute(ctx context.Context, disputeID string) (string, error) {
	d, err := s.deps.Gateway.Dispute(ctx, disputeID)
	if err != nil {
		return "", err
	}
	rec, ok, err := s.orderForPayment(ctx, d.PaymentID)
	if err != nil {
		return "", err
	}
	if !ok {
		return WebhookIgnored, nil
	}
	if err := s.deps.Repo.UpsertDispute(ctx, rec.Provider, rec.OrderID, d); err != nil {
		return "", err
	}
	state := "open"
	switch d.Status {
	case "won", "lost", "closed":
		state = d.Status
	}
	if err := s.deps.Repo.SetDisputeState(ctx, rec.OrderID, state); err != nil {
		return "", err
	}
	actor := "provider:" + rec.Provider
	details := map[string]any{"dispute_id": d.ID, "status": d.Status, "amount_paise": d.AmountPaise, "reason_code": d.ReasonCode}
	if d.RespondBy != nil {
		details["respond_by"] = d.RespondBy.Format(time.RFC3339)
	}
	s.audit(ctx, actor, "gateway.dispute_"+state, rec.OrderID, details)
	if state == "lost" && rec.PurchaseID != "" {
		if _, err := s.reverse(ctx, GatewayTokenHash(rec.Provider, rec.OrderID), "dispute_lost", s.deps.Clock.Now(), actor); err != nil {
			return "", err
		}
		// A lost chargeback returns the money: report it to Google like a refund.
		if rec.Channel == ChannelPlayUserChoice {
			if err := s.enqueueRefundReport(ctx, rec, "dispute_"+d.ID, d.AmountPaise); err != nil {
				return "", err
			}
		}
	}
	return WebhookApplied, nil
}

// ---------------------------------------------------------------- jobs

// PollGatewayOrders is the `poll-razorpay-orders` job: re-check open orders
// so a lost webhook or a closed app still credits; orders older than 24 h get
// a final check and are then expired.
func (s *Service) PollGatewayOrders(ctx context.Context) (checked, expired int, err error) {
	if err := s.gatewayReady(); err != nil {
		return 0, 0, err
	}
	orders, err := s.deps.Repo.OpenGatewayOrders(ctx, 500)
	if err != nil {
		return 0, 0, err
	}
	cutoff := s.deps.Clock.Now().Add(-24 * time.Hour)
	for _, o := range orders {
		checked++
		if err := s.syncGatewayOrder(ctx, o); err != nil {
			slog.WarnContext(ctx, "gateway poll re-check failed", "order_id", o.OrderID, "err", err)
			continue // never expire an order we could not check
		}
		if o.CreatedAt.Before(cutoff) {
			if err := s.deps.Repo.SetGatewayOrderState(ctx, o.OrderID, OrderExpired, "poll_timeout"); err != nil {
				return checked, expired, err
			}
			expired++
		}
	}
	return checked, expired, nil
}
