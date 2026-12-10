//go:build integration

package postgres_test

// Google Play Billing-only mode (Stage G, 10 Dec 2026): production keeps
// RAZORPAY_ENABLED=true but sets RAZORPAY_WEB_CHECKOUT_ENABLED=false and
// PLAY_ALT_BILLING_ENABLED=false. No client can start a new Razorpay order,
// while orders created before the switch still credit, refund and reconcile,
// and Google Play purchases keep working. Razorpay code stays dormant.

import (
	"context"
	"testing"
	"time"

	"dashuri/backend/internal/modules/ledger"
	"dashuri/backend/internal/modules/purchases"
	"dashuri/backend/internal/platform/auth"
	"dashuri/backend/internal/testsupport/pgtest"
)

func playOnly(m *moneyEnv) *purchases.Service {
	d := m.deps
	d.WebCheckout, d.AltBillingEnabled = false, false
	return purchases.NewService(d)
}

func TestPlayOnlyModeBlocksEveryNewRazorpayOrder(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)
	off := playOnly(m)

	list, err := off.ListDiamondPackages(ctx, principal(user))
	if err != nil || list.DirectCheckout != nil {
		t.Fatalf("catalogue still offers direct Razorpay: %+v err %v", list.DirectCheckout, err)
	}
	// Whatever the client claims (website, an old app, a hand-made request,
	// a forged choice-screen token): refused by the server, nothing stored.
	for _, req := range []purchases.CreateGatewayOrderRequest{
		{ProductId: webPack},
		{ProductId: webPack, Channel: "web"},
		{ProductId: webPack, Channel: "play_user_choice", ExternalTransactionToken: "forged", BillingState: "TN"},
	} {
		_, err := off.CreateGatewayOrder(ctx, principal(user), req)
		if code := ruleCode(err); code != "alternative_billing_required" && code != "alt_billing_disabled" {
			t.Fatalf("channel %q: order not refused: %v", req.Channel, err)
		}
	}
	if n := count(t, adm, `select count(*) from commerce.gateway_orders where user_id = $1`, user); n != 0 {
		t.Fatalf("%d Razorpay orders created in Play-only mode", n)
	}

	// Google Play still credits, once.
	token := "tok" + pgtest.UUID()[:8]
	m.play.set(token, 0, map[string]any{"obfuscatedExternalAccountId": purchases.SHA256Hex(user)})
	req := purchases.VerifyGooglePlayRequest{ProductId: "diamonds_14400", PurchaseToken: token}
	first, err := off.VerifyGooglePlayPurchase(ctx, principal(user), req)
	if err != nil || first.Status != "credited" || first.DiamondsCredited != 14400 {
		t.Fatalf("play purchase %+v %v", first, err)
	}
	again, err := off.VerifyGooglePlayPurchase(ctx, principal(user), req)
	if err != nil || again.PurchaseId != first.PurchaseId {
		t.Fatalf("replay %+v %v", again, err)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 14400 {
		t.Fatalf("balance %d, want 14400 once", b)
	}
	m.play.mu.Lock()
	acks := m.play.acks[token]
	m.play.mu.Unlock()
	if acks == 0 {
		t.Fatal("play purchase was not consumed")
	}
	ledgerBalanced(t, m, user)
}

func TestPlayOnlyModeKeepsEarlierRazorpayOrdersSafe(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)

	// Before the switch: one order credited (history), one paid at Razorpay
	// whose confirmation has not reached us yet.
	done := webCheckout(t, m, user)
	donePay := m.rzp.pay(done.ProviderOrderId, "captured", 0)
	if _, err := m.svc.VerifyGatewayPayment(ctx, principal(user), done.OrderId, verifyReq(done, donePay)); err != nil {
		t.Fatal(err)
	}
	open := webCheckout(t, m, user)
	openPay := m.rzp.pay(open.ProviderOrderId, "captured", 0)

	off := playOnly(m)
	// The late webhook still credits the paid order, exactly once.
	evBody, h := signed(rzpWebhook, eventID(), paymentEvent("payment.captured", openPay, open.ProviderOrderId))
	for i := 0; i < 2; i++ {
		if err := off.GatewayWebhook(ctx, evBody, h); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := off.VerifyGatewayPayment(ctx, principal(user), open.OrderId, verifyReq(open, openPay)); err != nil || got.State != "credited" {
		t.Fatalf("late callback %+v %v", got, err)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 2*webDiamonds {
		t.Fatalf("balance %d, want %d", b, 2*webDiamonds)
	}
	// History stays readable.
	for _, o := range []purchases.GatewayOrder{done, open} {
		got, err := off.GetGatewayOrder(ctx, principal(user), o.OrderId)
		if err != nil || got.State != "credited" {
			t.Fatalf("order %s %+v %v", o.OrderId, got, err)
		}
	}
	hist, err := off.PurchaseHistory(ctx, principal(user), "", 20)
	if err != nil || len(hist.Items) != 2 {
		t.Fatalf("history %d items %v", len(hist.Items), err)
	}
	// Reconciliation still runs cleanly over Razorpay.
	rep, err := off.ReconcilePayments(ctx, time.Now().Add(-time.Hour), time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if n := count(t, adm, `select count(*) from finance.reconciliation_items where run_id = $1 and kind = 'ledger_mismatch'`, rep.RunID); n != 0 {
		t.Fatalf("ledger mismatch after the switch: %d", n)
	}
	// Staff can still refund an earlier order.
	fin := principal(pgtest.NewUser(t, adm, true, "finance"), auth.RoleFinance)
	if rf, err := off.RefundGatewayOrder(ctx, fin, done.OrderId, purchases.RefundRequest{Reason: "customer request"}); err != nil || rf.Status != "processed" {
		t.Fatalf("refund %+v %v", rf, err)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != webDiamonds {
		t.Fatalf("balance after refund %d, want %d", b, webDiamonds)
	}
	ledgerBalanced(t, m, user)
}

func TestPlayCancelledAndUnknownTokensNeverCredit(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)
	off := playOnly(m)

	cancelled := "tok" + pgtest.UUID()[:8]
	m.play.set(cancelled, 1, map[string]any{"obfuscatedExternalAccountId": purchases.SHA256Hex(user)})
	res, err := off.VerifyGooglePlayPurchase(ctx, principal(user), purchases.VerifyGooglePlayRequest{ProductId: "diamonds_14400", PurchaseToken: cancelled})
	if err != nil || res.Status != "rejected" || res.DiamondsCredited != 0 {
		t.Fatalf("cancelled %+v %v", res, err)
	}
	_, err = off.VerifyGooglePlayPurchase(ctx, principal(user), purchases.VerifyGooglePlayRequest{ProductId: "diamonds_14400", PurchaseToken: "never-issued-" + pgtest.UUID()[:8]})
	if ruleCode(err) != "purchase_token_invalid" {
		t.Fatalf("unknown token: %v", err)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 0 {
		t.Fatalf("credited %d without a completed purchase", b)
	}
}
