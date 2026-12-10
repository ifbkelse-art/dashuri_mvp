//go:build integration

package postgres_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"dashuri/backend/internal/adapters/postgres"
	"dashuri/backend/internal/adapters/razorpay"
	"dashuri/backend/internal/modules/ledger"
	"dashuri/backend/internal/modules/purchases"
	"dashuri/backend/internal/platform/auth"
	"dashuri/backend/internal/testsupport/pgtest"
)

func checkout(t *testing.T, m *moneyEnv, user string) purchases.GatewayOrder {
	t.Helper()
	o, err := m.svc.CreateGatewayOrder(context.Background(), principal(user), purchases.CreateGatewayOrderRequest{ProductId: "diamonds_59915"})
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func verifyReq(o purchases.GatewayOrder, paymentID string) purchases.VerifyGatewayPaymentRequest {
	return purchases.VerifyGatewayPaymentRequest{ProviderOrderId: o.ProviderOrderId, ProviderPaymentId: paymentID,
		ProviderSignature: razorpay.HMACHex(rzpSecret, []byte(o.ProviderOrderId+"|"+paymentID))}
}

func TestRazorpayOrderUsesServerPriceAndNoSecret(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	user := pgtest.NewUser(t, adm, true)
	o := checkout(t, m, user)
	if o.AmountPaise != 99900 || o.Diamonds != 70490 || o.Currency != "INR" || o.KeyId != rzpKey || o.State != "created" ||
		o.Environment != "test" || o.ProviderOrderId == "" || o.Provider != "razorpay" {
		t.Fatalf("%+v", o)
	}
	m.rzp.mu.Lock()
	remote := m.rzp.orders[o.ProviderOrderId]
	m.rzp.mu.Unlock()
	if toI(remote["amount"]) != 99900 || remote["receipt"] != o.OrderId {
		t.Fatalf("provider order %+v", remote)
	}
	// Minors and restricted accounts cannot buy.
	minor := pgtest.NewUser(t, adm, false)
	p := principal(minor)
	p.AgeEligible = false
	if _, err := m.svc.CreateGatewayOrder(context.Background(), p, purchases.CreateGatewayOrderRequest{ProductId: "diamonds_59915"}); ruleCode(err) != "not_age_eligible" {
		t.Fatalf("minor: %v", err)
	}
	if _, err := m.svc.CreateGatewayOrder(context.Background(), principal(user), purchases.CreateGatewayOrderRequest{ProductId: "nope"}); ruleCode(err) != "product_unknown" {
		t.Fatalf("unknown product: %v", err)
	}
}

func TestClientCallbackAloneNeverCredits(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)
	o := checkout(t, m, user)

	// A forged signature is refused and audited.
	bad := verifyReq(o, "pay_forged")
	bad.ProviderSignature = "00"
	if _, err := m.svc.VerifyGatewayPayment(ctx, principal(user), o.OrderId, bad); ruleCode(err) != "signature_invalid" {
		t.Fatalf("forged: %v", err)
	}
	// A correctly signed callback for a payment the provider never captured
	// (e.g. replayed from another order, or still pending) credits nothing.
	if got, err := m.svc.VerifyGatewayPayment(ctx, principal(user), o.OrderId, verifyReq(o, "pay_unknown")); err != nil || got.State != "created" {
		t.Fatalf("%+v %v", got, err)
	}
	failed := m.rzp.pay(o.ProviderOrderId, "failed", 0)
	if got, _ := m.svc.VerifyGatewayPayment(ctx, principal(user), o.OrderId, verifyReq(o, failed)); got.State != "created" {
		t.Fatalf("failed payment credited: %+v", got)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 0 {
		t.Fatalf("credited without capture: %d", b)
	}
	// Another user cannot verify or read the order.
	other := pgtest.NewUser(t, adm, true)
	if _, err := m.svc.GetGatewayOrder(ctx, principal(other), o.OrderId); ruleCode(err) != "not_found" {
		t.Fatalf("other user: %v", err)
	}
	if n := count(t, adm, `select count(*) from audit.events where action = 'gateway.checkout_signature_invalid' and target = $1`, o.OrderId); n != 1 {
		t.Fatalf("audit %d", n)
	}
}

func TestCapturedPaymentCreditsOnceAcrossVerifyWebhookAndPoll(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)
	o := checkout(t, m, user)
	payID := m.rzp.pay(o.ProviderOrderId, "captured", 0)

	var wg sync.WaitGroup
	var mu sync.Mutex
	var errs []error
	note := func(err error) {
		if err != nil {
			mu.Lock()
			errs = append(errs, err)
			mu.Unlock()
		}
	}
	for i := 0; i < 5; i++ {
		wg.Add(3)
		go func() {
			defer wg.Done()
			_, err := m.svc.VerifyGatewayPayment(ctx, principal(user), o.OrderId, verifyReq(o, payID))
			note(err)
		}()
		go func(i int) {
			defer wg.Done()
			body, h := signed(rzpWebhook, "evt_capture_"+string(rune('a'+i)), paymentEvent("payment.captured", payID, o.ProviderOrderId))
			note(m.svc.GatewayWebhook(ctx, body, h))
		}(i)
		go func() { defer wg.Done(); _, _, err := m.svc.PollGatewayOrders(ctx); note(err) }()
	}
	wg.Wait()
	if len(errs) > 0 {
		t.Fatalf("errors: %v", errs)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 70490 {
		t.Fatalf("balance %d, want 70490 exactly once", b)
	}
	if n := count(t, adm, `select count(*) from ledger.journal_entries where idempotency_key = $1`, "purchase_credit:razorpay:"+o.OrderId); n != 1 {
		t.Fatalf("entries %d", n)
	}
	got, err := m.svc.GetGatewayOrder(ctx, principal(user), o.OrderId)
	if err != nil || got.State != "credited" || got.DiamondsCredited != 70490 {
		t.Fatalf("%+v %v", got, err)
	}
	var fee, price int64
	if err := adm.QueryRow(ctx, `select p.fee_paise, pu.price_paise from commerce.gateway_orders o
		join commerce.gateway_payments p on p.provider_payment_id = o.paid_payment_id
		join commerce.purchases pu on pu.id = o.purchase_id where o.order_id = $1`, o.OrderId).Scan(&fee, &price); err != nil || fee != 236 || price != 99900 {
		t.Fatalf("fee=%d price=%d %v", fee, price, err)
	}
	hist, err := m.svc.PurchaseHistory(ctx, principal(user), "", 10)
	if err != nil || len(hist.Items) != 1 || hist.Items[0].Rail != "razorpay" || *hist.Items[0].PricePaise != 99900 {
		t.Fatalf("%+v %v", hist, err)
	}
}

func TestAuthorizedPaymentIsCapturedThenCredited(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)
	o := checkout(t, m, user)
	payID := m.rzp.pay(o.ProviderOrderId, "authorized", 0)
	got, err := m.svc.VerifyGatewayPayment(ctx, principal(user), o.OrderId, verifyReq(o, payID))
	if err != nil || got.State != "credited" {
		t.Fatalf("%+v %v", got, err)
	}
	if m.rzp.captures != 1 {
		t.Fatalf("captures %d", m.rzp.captures)
	}
}

func TestAmountMismatchNeverCredits(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)
	o := checkout(t, m, user)
	payID := m.rzp.pay(o.ProviderOrderId, "captured", 100) // ₹1 instead of ₹1,199
	got, err := m.svc.VerifyGatewayPayment(ctx, principal(user), o.OrderId, verifyReq(o, payID))
	if err != nil || got.State != "failed" {
		t.Fatalf("%+v %v", got, err)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 0 {
		t.Fatalf("credited a short payment: %d", b)
	}
	// A later exact capture on the same order still does not credit a mismatched order.
	m.rzp.pay(o.ProviderOrderId, "captured", 0)
	if _, err := m.svc.SyncGatewayOrder(ctx, principal(pgtest.NewUser(t, adm, true, "finance"), auth.RoleFinance), o.OrderId); err != nil {
		t.Fatal(err)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 0 {
		t.Fatalf("credited after mismatch: %d", b)
	}
}

func TestWebhookSignatureAndReplay(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)
	o := checkout(t, m, user)
	payID := m.rzp.pay(o.ProviderOrderId, "captured", 0)
	ev := paymentEvent("payment.captured", payID, o.ProviderOrderId)

	// Signed with the key secret instead of the webhook secret: refused, not stored.
	body, h := signed(rzpSecret, "evt_bad", ev)
	if err := m.svc.GatewayWebhook(ctx, body, h); err == nil {
		t.Fatalf("bad signature accepted: %v", err)
	}
	if n := count(t, adm, `select count(*) from finance.webhook_events where event_id = 'evt_bad'`); n != 0 {
		t.Fatal("unsigned delivery stored")
	}
	body, h = signed(rzpWebhook, "evt_ok", ev)
	for i := 0; i < 3; i++ { // retries and replays of the same event
		if err := m.svc.GatewayWebhook(ctx, body, h); err != nil {
			t.Fatal(err)
		}
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 70490 {
		t.Fatalf("balance %d", b)
	}
	var attempts int
	var outcome string
	if err := adm.QueryRow(ctx, `select attempts, outcome from finance.webhook_events where provider = 'razorpay' and event_id = 'evt_ok'`).
		Scan(&attempts, &outcome); err != nil || attempts != 3 || outcome != "applied" {
		t.Fatalf("attempts=%d outcome=%s %v", attempts, outcome, err)
	}
	// Payloads are immutable.
	if _, err := adm.Exec(ctx, `update finance.webhook_events set payload = '{}' where event_id = 'evt_ok'`); err == nil {
		t.Fatal("payload was mutable")
	}
	// An event for a payment that is not ours is ignored, not an error.
	body, h = signed(rzpWebhook, "evt_foreign", paymentEvent("payment.captured", "pay_x", "order_someone_else"))
	if err := m.svc.GatewayWebhook(ctx, body, h); err != nil {
		t.Fatal(err)
	}
}

func TestFullRefundReversesOnlyUnspentDiamonds(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)
	o := checkout(t, m, user)
	payID := m.rzp.pay(o.ProviderOrderId, "captured", 0)
	if _, err := m.svc.VerifyGatewayPayment(ctx, principal(user), o.OrderId, verifyReq(o, payID)); err != nil {
		t.Fatal(err)
	}
	// The customer spends 4,000 Diamonds before the refund.
	store := postgres.LedgerStore{Pool: api}
	spend, err := ledger.CallSettlement(ledger.CallCharge{CallID: pgtest.UUID(), CustomerID: user, HostID: pgtest.NewUser(t, adm, true, "customer", "host"),
		FromPurchased: 4000, HostBeans: 2399, RuleSetVersion: "2026-11-17-founder", At: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Post(ctx, spend); err != nil {
		t.Fatal(err)
	}
	fin := principal(pgtest.NewUser(t, adm, true, "finance"), auth.RoleFinance)
	// Staff cannot refund more than was paid, nor their own purchase.
	if _, err := m.svc.RefundGatewayOrder(ctx, fin, o.OrderId, purchases.RefundRequest{AmountPaise: 119901, Reason: "customer request"}); ruleCode(err) != "refund_exceeds_remaining" {
		t.Fatalf("over-refund: %v", err)
	}
	if _, err := m.svc.RefundGatewayOrder(ctx, principal(user, auth.RoleFinance), o.OrderId, purchases.RefundRequest{Reason: "self refund"}); ruleCode(err) != "own_order" {
		t.Fatalf("own refund: %v", err)
	}
	rf, err := m.svc.RefundGatewayOrder(ctx, fin, o.OrderId, purchases.RefundRequest{Reason: "customer request"})
	if err != nil || rf.AmountPaise != 99900 || rf.Status != "processed" {
		t.Fatalf("%+v %v", rf, err)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 0 {
		t.Fatalf("unspent not reversed: %d", b)
	}
	var reversed, unrecovered int64
	if err := adm.QueryRow(ctx, `select reversed_diamonds, unrecovered_diamonds from commerce.purchases p
		join commerce.gateway_orders o on o.purchase_id = p.id where o.order_id = $1`, o.OrderId).Scan(&reversed, &unrecovered); err != nil ||
		reversed != 66490 || unrecovered != 4000 {
		t.Fatalf("reversed=%d unrecovered=%d %v", reversed, unrecovered, err)
	}
	// The refund webhook arriving afterwards changes nothing.
	body, h := signed(rzpWebhook, eventID(), entityEvent("refund.processed", "refund", rf.ProviderRefundID, map[string]any{"payment_id": payID}))
	if err := m.svc.GatewayWebhook(ctx, body, h); err != nil {
		t.Fatal(err)
	}
	if n := count(t, adm, `select count(*) from ledger.journal_entries where entry_type = 'purchase_reversal' and reference =
		(select purchase_id::text from commerce.gateway_orders where order_id = $1)`, o.OrderId); n != 1 {
		t.Fatalf("reversals %d", n)
	}
}

func TestPartialDashboardRefundIsFlaggedNotReversed(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)
	o := checkout(t, m, user)
	payID := m.rzp.pay(o.ProviderOrderId, "captured", 0)
	if _, err := m.svc.VerifyGatewayPayment(ctx, principal(user), o.OrderId, verifyReq(o, payID)); err != nil {
		t.Fatal(err)
	}
	rfID := m.rzp.providerRefund(payID, 50000)
	body, h := signed(rzpWebhook, eventID(), entityEvent("refund.processed", "refund", rfID, map[string]any{"payment_id": payID}))
	if err := m.svc.GatewayWebhook(ctx, body, h); err != nil {
		t.Fatal(err)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 70490 {
		t.Fatalf("partial refund moved Diamonds: %d", b)
	}
	if n := count(t, adm, `select count(*) from audit.events where action = 'gateway.partial_refund_review' and target = $1`, o.OrderId); n != 1 {
		t.Fatalf("partial refund not flagged: %d", n)
	}
	// Reconciliation records it as an open finding (once, even if run twice).
	// Only the first run reports it as new, so the ERROR alert emails once.
	for i := 0; i < 2; i++ {
		rep, err := m.svc.ReconcilePayments(ctx, time.Now().Add(-time.Hour), time.Now().Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 && rep.NewFindings < 1 {
			t.Fatalf("first run: new findings %d", rep.NewFindings)
		}
		if i == 1 && rep.NewFindings != 0 {
			t.Fatalf("second run re-reported %d open findings as new", rep.NewFindings)
		}
	}
	if n := count(t, adm, `select count(*) from finance.reconciliation_items where kind = 'partial_refund_review' and reference = $1 and resolved_at is null`, o.OrderId); n != 1 {
		t.Fatalf("findings %d", n)
	}
}

func TestLostDisputeReversesPurchase(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)
	o := checkout(t, m, user)
	payID := m.rzp.pay(o.ProviderOrderId, "captured", 0)
	if _, err := m.svc.VerifyGatewayPayment(ctx, principal(user), o.OrderId, verifyReq(o, payID)); err != nil {
		t.Fatal(err)
	}
	d := m.rzp.dispute(payID, "open", 99900)
	body, h := signed(rzpWebhook, eventID(), entityEvent("payment.dispute.created", "dispute", d, map[string]any{"payment_id": payID}))
	if err := m.svc.GatewayWebhook(ctx, body, h); err != nil {
		t.Fatal(err)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 70490 {
		t.Fatalf("opening a dispute moved Diamonds: %d", b)
	}
	m.rzp.set(m.rzp.disputes, d, map[string]any{"status": "lost"})
	body, h = signed(rzpWebhook, eventID(), entityEvent("payment.dispute.lost", "dispute", d, map[string]any{"payment_id": payID}))
	if err := m.svc.GatewayWebhook(ctx, body, h); err != nil {
		t.Fatal(err)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 0 {
		t.Fatalf("lost dispute not reversed: %d", b)
	}
	var state string
	if err := adm.QueryRow(ctx, `select dispute_state from commerce.gateway_orders where order_id = $1`, o.OrderId).Scan(&state); err != nil || state != "lost" {
		t.Fatalf("%s %v", state, err)
	}
}

func TestReconciliationRepairsMissedCreditAndChecksLedger(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)
	o := checkout(t, m, user)
	m.rzp.pay(o.ProviderOrderId, "captured", 0) // webhook lost, app closed
	rep, err := m.svc.ReconcilePayments(ctx, time.Now().Add(-time.Hour), time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 70490 {
		t.Fatalf("reconciliation did not repair the credit: %d (report %+v)", b, rep)
	}
	var status string
	if err := adm.QueryRow(ctx, `select status from finance.reconciliation_runs where id = $1`, rep.RunID).Scan(&status); err != nil || status == "error" {
		t.Fatalf("run status %s %v", status, err)
	}
	if n := count(t, adm, `select count(*) from finance.reconciliation_items where run_id = $1 and kind = 'ledger_mismatch'`, rep.RunID); n != 0 {
		t.Fatalf("ledger mismatch on a correct credit: %d", n)
	}
}

func TestOrderCreationIsRateLimited(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	m.deps.MaxOrdersPerHour = 2
	svc := purchases.NewService(m.deps)
	user := pgtest.NewUser(t, adm, true)
	for i := 0; i < 2; i++ {
		if _, err := svc.CreateGatewayOrder(context.Background(), principal(user), purchases.CreateGatewayOrderRequest{ProductId: "diamonds_5570"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.CreateGatewayOrder(context.Background(), principal(user), purchases.CreateGatewayOrderRequest{ProductId: "diamonds_5570"}); ruleCode(err) != "too_many_orders" {
		t.Fatalf("want too_many_orders, got %v", err)
	}
}

// Paying Razorpay directly credits the pack's direct_diamonds (Economy V2:
// 63 Diamonds per ₹1 plus the pack bonus); Google Play gets 85% of it. The
// switch turns direct checkout off.
func TestDirectRazorpayOrderCreditsDirectDiamondsAndTheSwitchTurnsItOff(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)

	on := purchases.NewService(m.deps)
	list, err := on.ListDiamondPackages(ctx, principal(user))
	if err != nil || list.DirectCheckout == nil || list.DirectCheckout.BonusBPS != 0 {
		t.Fatalf("catalogue %+v err %v", list.DirectCheckout, err)
	}
	var item *purchases.DiamondPackageItem
	for i := range list.Items {
		if list.Items[i].ProductId == "diamonds_59915" {
			item = &list.Items[i]
		}
	}
	if item == nil || item.Diamonds != 59915 || item.DirectDiamonds != 70490 || item.PricePaise != 99900 {
		t.Fatalf("₹999 pack %+v", item)
	}
	o, err := on.CreateGatewayOrder(ctx, principal(user), purchases.CreateGatewayOrderRequest{ProductId: "diamonds_59915", Channel: "web"})
	if err != nil {
		t.Fatal(err)
	}
	if o.AmountPaise != 99900 || o.Diamonds != 70490 || o.Channel != "web" {
		t.Fatalf("order %+v", o)
	}
	pay := m.rzp.pay(o.ProviderOrderId, "captured", 0)
	got, err := on.VerifyGatewayPayment(ctx, principal(user), o.OrderId, verifyReq(o, pay))
	if err != nil || got.State != "credited" || got.DiamondsCredited != 70490 {
		t.Fatalf("verify %+v err %v", got, err)
	}

	// Switched off: no catalogue entry and no new direct orders.
	m.deps.WebCheckout = false
	off := purchases.NewService(m.deps)
	list, err = off.ListDiamondPackages(ctx, principal(user))
	if err != nil || list.DirectCheckout != nil {
		t.Fatalf("catalogue still offers direct checkout: %+v err %v", list.DirectCheckout, err)
	}
	if _, err = off.CreateGatewayOrder(ctx, principal(user), purchases.CreateGatewayOrderRequest{ProductId: "diamonds_59915", Channel: "web"}); err == nil {
		t.Fatal("a direct order was accepted while the switch is off")
	}
}

// A refund the provider made but we never recorded (lost response, or a
// dashboard refund whose webhook has not arrived) must stop a new staff
// refund: sending another would refund the customer twice.
func TestStaffRefundStopsOnUnrecordedProviderRefund(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)
	o := checkout(t, m, user)
	payID := m.rzp.pay(o.ProviderOrderId, "captured", 0)
	if _, err := m.svc.VerifyGatewayPayment(ctx, principal(user), o.OrderId, verifyReq(o, payID)); err != nil {
		t.Fatal(err)
	}
	fin := principal(pgtest.NewUser(t, adm, true, "finance"), auth.RoleFinance)
	// The first ₹200 refund went through at the provider; its response was lost.
	lost := m.rzp.providerRefund(payID, 20000)
	if _, err := m.svc.RefundGatewayOrder(ctx, fin, o.OrderId, purchases.RefundRequest{AmountPaise: 20000, Reason: "retry after timeout"}); ruleCode(err) != "refund_found_at_provider" {
		t.Fatalf("duplicate refund not stopped: %v", err)
	}
	m.rzp.mu.Lock()
	n := 0
	for _, r := range m.rzp.refunds {
		if r["payment_id"] == payID {
			n++
		}
	}
	m.rzp.mu.Unlock()
	if n != 1 {
		t.Fatalf("provider refunds %d, want 1", n)
	}
	// The lost refund is now recorded, so finance sees it and the order is
	// flagged partial.
	if c := count(t, adm, `select count(*) from commerce.gateway_refunds where provider_refund_id = $1`, lost); c != 1 {
		t.Fatalf("lost refund not recorded: %d", c)
	}
	// With the state known, a deliberate second refund is allowed, capped by what remains.
	if _, err := m.svc.RefundGatewayOrder(ctx, fin, o.OrderId, purchases.RefundRequest{AmountPaise: 99900, Reason: "rest"}); ruleCode(err) != "refund_exceeds_remaining" {
		t.Fatalf("cap: %v", err)
	}
	rf, err := m.svc.RefundGatewayOrder(ctx, fin, o.OrderId, purchases.RefundRequest{Reason: "rest"})
	if err != nil || rf.AmountPaise != 79900 {
		t.Fatalf("%+v %v", rf, err)
	}
}
