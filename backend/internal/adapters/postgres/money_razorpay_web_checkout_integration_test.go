//go:build integration

package postgres_test

// Website checkout (channel "web"): every order and timing case the browser
// can produce. The browser's success callback is only a hint; the server
// credits a pack's direct_diamonds once, and only for an exact captured
// payment (docs/engineering/RAZORPAY_WEBSITE_CHECKOUT_IMPLEMENTATION.md).

import (
	"context"
	"testing"

	"dashuri/backend/internal/modules/ledger"
	"dashuri/backend/internal/modules/purchases"
	"dashuri/backend/internal/testsupport/pgtest"
)

// ₹999 pack: 59,915 Diamonds on Google Play, 70,490 paying Razorpay directly.
const webPack, webPaise, webDiamonds = "diamonds_59915", int64(99900), int64(70490)

func webCheckout(t *testing.T, m *moneyEnv, user string) purchases.GatewayOrder {
	t.Helper()
	o, err := m.svc.CreateGatewayOrder(context.Background(), principal(user), purchases.CreateGatewayOrderRequest{ProductId: webPack, Channel: "web"})
	if err != nil {
		t.Fatal(err)
	}
	if o.Channel != "web" || o.AmountPaise != webPaise || o.Diamonds != webDiamonds || o.State != "created" || o.KeyId == "" {
		t.Fatalf("web order %+v", o)
	}
	return o
}

// creditedOnce checks the wallet, the single journal entry, and that every
// journal entry touching the user balances to zero per currency.
func creditedOnce(t *testing.T, m *moneyEnv, user string, o purchases.GatewayOrder) {
	t.Helper()
	if b := balance(t, m.api, user, ledger.UserDiamondPurchased); b != webDiamonds {
		t.Fatalf("purchased balance %d, want %d exactly once", b, webDiamonds)
	}
	if n := count(t, m.admin, `select count(*) from ledger.journal_entries where idempotency_key = $1`, "purchase_credit:razorpay:"+o.OrderId); n != 1 {
		t.Fatalf("journal entries %d", n)
	}
	ledgerBalanced(t, m, user)
	got, err := m.svc.GetGatewayOrder(context.Background(), principal(user), o.OrderId)
	if err != nil || got.State != "credited" || got.DiamondsCredited != webDiamonds {
		t.Fatalf("order after credit %+v %v", got, err)
	}
}

// ledgerBalanced: every journal entry touching the user sums to zero per currency.
func ledgerBalanced(t *testing.T, m *moneyEnv, user string) {
	t.Helper()
	if n := count(t, m.admin, `select count(*) from (select p.entry_id from ledger.postings p
		where p.entry_id in (select entry_id from ledger.postings where account_id in (select id from ledger.accounts where owner_user_id = $1))
		group by p.entry_id, p.currency having sum(p.amount) <> 0) x`, user); n != 0 {
		t.Fatalf("%d unbalanced journal entries", n)
	}
}

func TestWebCheckoutWebhookFirstThenCallbackCreditsOnce(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)
	o := webCheckout(t, m, user)
	payID := m.rzp.pay(o.ProviderOrderId, "captured", 0)

	body, h := signed(rzpWebhook, eventID(), paymentEvent("payment.captured", payID, o.ProviderOrderId))
	if err := m.svc.GatewayWebhook(ctx, body, h); err != nil {
		t.Fatal(err)
	}
	// The browser's callback arrives late: it reports the credited order and credits nothing more.
	got, err := m.svc.VerifyGatewayPayment(ctx, principal(user), o.OrderId, verifyReq(o, payID))
	if err != nil || got.State != "credited" {
		t.Fatalf("late callback %+v %v", got, err)
	}
	creditedOnce(t, m, user, o)
}

func TestWebCheckoutCallbackFirstThenWebhookCreditsOnce(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)
	o := webCheckout(t, m, user)
	payID := m.rzp.pay(o.ProviderOrderId, "captured", 0)

	if got, err := m.svc.VerifyGatewayPayment(ctx, principal(user), o.OrderId, verifyReq(o, payID)); err != nil || got.State != "credited" {
		t.Fatalf("callback %+v %v", got, err)
	}
	// Razorpay redelivers the SAME event (same X-Razorpay-Event-Id, same
	// signed body) when it does not see a 2xx in time: it changes nothing.
	evID := eventID()
	body, h := signed(rzpWebhook, evID, paymentEvent("payment.captured", payID, o.ProviderOrderId))
	for i := 0; i < 2; i++ {
		if err := m.svc.GatewayWebhook(ctx, body, h); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, m.admin, `select count(*) from finance.webhook_events where provider = 'razorpay' and event_id = $1`, evID); n != 1 {
		t.Fatalf("event rows %d, want one row for the redelivered event", n)
	}
	if n := count(t, m.admin, `select attempts from finance.webhook_events where provider = 'razorpay' and event_id = $1`, evID); n != 2 {
		t.Fatalf("attempts %d, want 2 deliveries recorded", n)
	}
	creditedOnce(t, m, user, o)
}

// The customer closes the tab while UPI is still pending; the payment is
// captured later and the order is credited without the browser.
func TestWebCheckoutPendingThenCapturedAfterCustomerLeft(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)
	o := webCheckout(t, m, user)

	if got, err := m.svc.GetGatewayOrder(ctx, principal(user), o.OrderId); err != nil || got.State != "created" {
		t.Fatalf("pending %+v %v", got, err)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 0 {
		t.Fatalf("credited before payment: %d", b)
	}
	m.rzp.pay(o.ProviderOrderId, "captured", 0) // captured with no callback and no webhook
	if _, _, err := m.svc.PollGatewayOrders(ctx); err != nil {
		t.Fatal(err)
	}
	creditedOnce(t, m, user, o)
	// Coming back to the result page re-reads the order: still exactly once.
	if _, _, err := m.svc.PollGatewayOrders(ctx); err != nil {
		t.Fatal(err)
	}
	creditedOnce(t, m, user, o)
}

// Razorpay lets the customer retry inside the same checkout: a failed
// attempt then a captured one on the same order credits once.
func TestWebCheckoutFailedAttemptThenRetrySucceeds(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)
	o := webCheckout(t, m, user)

	failed := m.rzp.pay(o.ProviderOrderId, "failed", 0)
	body, h := signed(rzpWebhook, eventID(), paymentEvent("payment.failed", failed, o.ProviderOrderId))
	if err := m.svc.GatewayWebhook(ctx, body, h); err != nil {
		t.Fatal(err)
	}
	if got, err := m.svc.GetGatewayOrder(ctx, principal(user), o.OrderId); err != nil || got.State != "created" {
		t.Fatalf("a failed attempt must leave the order open for a retry: %+v %v", got, err)
	}
	ok := m.rzp.pay(o.ProviderOrderId, "captured", 0)
	if got, err := m.svc.VerifyGatewayPayment(ctx, principal(user), o.OrderId, verifyReq(o, ok)); err != nil || got.State != "credited" {
		t.Fatalf("retry %+v %v", got, err)
	}
	creditedOnce(t, m, user, o)
}

// UPI, card and netbanking only differ in the payment's method; each is
// credited the same way and the method is recorded for finance.
func TestWebCheckoutPaymentMethodsCreditTheSame(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	for _, method := range []string{"upi", "card", "netbanking"} {
		user := pgtest.NewUser(t, adm, true)
		o := webCheckout(t, m, user)
		payID := m.rzp.pay(o.ProviderOrderId, "captured", 0)
		m.rzp.set(m.rzp.payments, payID, map[string]any{"method": method})
		if got, err := m.svc.VerifyGatewayPayment(ctx, principal(user), o.OrderId, verifyReq(o, payID)); err != nil || got.State != "credited" {
			t.Fatalf("%s: %+v %v", method, got, err)
		}
		creditedOnce(t, m, user, o)
		if n := count(t, adm, `select count(*) from commerce.gateway_payments where provider_payment_id = $1 and method = $2`, payID, method); n != 1 {
			t.Fatalf("%s: method not recorded", method)
		}
	}
}

func TestWebCheckoutCurrencyMismatchNeverCredits(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)
	o := webCheckout(t, m, user)
	payID := m.rzp.pay(o.ProviderOrderId, "captured", 0)
	m.rzp.set(m.rzp.payments, payID, map[string]any{"currency": "USD"})
	got, err := m.svc.VerifyGatewayPayment(ctx, principal(user), o.OrderId, verifyReq(o, payID))
	if err != nil || got.State == "credited" {
		t.Fatalf("wrong currency credited: %+v %v", got, err)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 0 {
		t.Fatalf("credited a payment in another currency: %d", b)
	}
}

// A signed callback from another order, or another customer's order id,
// is refused: an order is only ever verified by its owner with its own ids.
func TestWebCheckoutOrderOwnershipAndMismatch(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	alice, bob := pgtest.NewUser(t, adm, true), pgtest.NewUser(t, adm, true)
	a, b := webCheckout(t, m, alice), webCheckout(t, m, bob)
	payB := m.rzp.pay(b.ProviderOrderId, "captured", 0)

	// Alice replays Bob's (validly signed) payment against her own order.
	if _, err := m.svc.VerifyGatewayPayment(ctx, principal(alice), a.OrderId, verifyReq(b, payB)); ruleCode(err) != "order_mismatch" {
		t.Fatalf("cross-order replay: %v", err)
	}
	// Alice tries Bob's order directly.
	if _, err := m.svc.VerifyGatewayPayment(ctx, principal(alice), b.OrderId, verifyReq(b, payB)); ruleCode(err) != "not_found" {
		t.Fatalf("other customer's order: %v", err)
	}
	if bal := balance(t, api, alice, ledger.UserDiamondPurchased); bal != 0 {
		t.Fatalf("alice credited %d", bal)
	}
	// Bob's own callback still works, once.
	if got, err := m.svc.VerifyGatewayPayment(ctx, principal(bob), b.OrderId, verifyReq(b, payB)); err != nil || got.State != "credited" {
		t.Fatalf("bob %+v %v", got, err)
	}
	creditedOnce(t, m, bob, b)
}

// Two checkout attempts (double click, or reopening the page) create two
// orders; only the one actually paid is credited, the other expires unpaid.
func TestWebCheckoutDuplicateAttemptsCreditOnlyThePaidOrder(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)
	first, second := webCheckout(t, m, user), webCheckout(t, m, user)
	if first.OrderId == second.OrderId || first.ProviderOrderId == second.ProviderOrderId {
		t.Fatal("two attempts share an order")
	}
	payID := m.rzp.pay(second.ProviderOrderId, "captured", 0)
	if _, err := m.svc.VerifyGatewayPayment(ctx, principal(user), second.OrderId, verifyReq(second, payID)); err != nil {
		t.Fatal(err)
	}
	creditedOnce(t, m, user, second)
	if got, err := m.svc.GetGatewayOrder(ctx, principal(user), first.OrderId); err != nil || got.State == "credited" {
		t.Fatalf("unpaid attempt %+v %v", got, err)
	}
	hist, err := m.svc.PurchaseHistory(ctx, principal(user), "", 10)
	if err != nil || len(hist.Items) != 1 || hist.Items[0].Diamonds != webDiamonds || hist.Items[0].Rail != "razorpay" {
		t.Fatalf("history %+v %v", hist, err)
	}
}

// A website purchase lands in the same wallet the Android app reads, and a
// full refund reverses it there.
func TestWebCheckoutSameWalletAndRefund(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)
	o := webCheckout(t, m, user)
	payID := m.rzp.pay(o.ProviderOrderId, "captured", 0)
	if _, err := m.svc.VerifyGatewayPayment(ctx, principal(user), o.OrderId, verifyReq(o, payID)); err != nil {
		t.Fatal(err)
	}
	creditedOnce(t, m, user, o)
	// A refund made in the Razorpay dashboard arrives by webhook.
	rf := m.rzp.providerRefund(payID, webPaise)
	body, h := signed(rzpWebhook, eventID(), entityEvent("refund.processed", "refund", rf, map[string]any{"payment_id": payID, "amount": webPaise, "status": "processed"}))
	if err := m.svc.GatewayWebhook(ctx, body, h); err != nil {
		t.Fatal(err)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 0 {
		t.Fatalf("refunded purchase still in wallet: %d", b)
	}
	// Exactly one reversal entry, for this purchase, taking back exactly the credited Diamonds.
	ref := `(select purchase_id::text from commerce.gateway_orders where order_id = $1)`
	if n := count(t, adm, `select count(*) from ledger.journal_entries where entry_type = 'purchase_reversal' and reference = `+ref, o.OrderId); n != 1 {
		t.Fatalf("reversal entries %d", n)
	}
	if n := count(t, adm, `select coalesce(-sum(p.amount), 0) from ledger.postings p
		join ledger.journal_entries e on e.id = p.entry_id
		join ledger.accounts a on a.id = p.account_id
		where e.entry_type = 'purchase_reversal' and e.reference = `+ref+` and a.owner_user_id = $2 and p.currency = 'DIAMOND'`, o.OrderId, user); n != webDiamonds {
		t.Fatalf("reversed %d Diamonds from the user, want %d", n, webDiamonds)
	}
	// The same refund webhook again does not reverse twice.
	body, h = signed(rzpWebhook, eventID(), entityEvent("refund.processed", "refund", rf, map[string]any{"payment_id": payID, "amount": webPaise, "status": "processed"}))
	if err := m.svc.GatewayWebhook(ctx, body, h); err != nil {
		t.Fatal(err)
	}
	if n := count(t, adm, `select count(*) from ledger.journal_entries where entry_type = 'purchase_reversal' and reference = `+ref, o.OrderId); n != 1 {
		t.Fatalf("reversal entries after a repeated refund event %d", n)
	}
	ledgerBalanced(t, m, user)
}
