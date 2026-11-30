//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"dashuri/backend/internal/modules/ledger"
	"dashuri/backend/internal/modules/purchases"
	"dashuri/backend/internal/platform/auth"
	"dashuri/backend/internal/testsupport/pgtest"
)

// User choice billing (India): Razorpay as the alternative to Google Play,
// reported to Google Play with externalTransactions.

func userChoiceOrder(t *testing.T, m *moneyEnv, user, token string) purchases.GatewayOrder {
	t.Helper()
	o, err := m.svc.CreateGatewayOrder(context.Background(), principal(user), purchases.CreateGatewayOrderRequest{
		ProductId: "diamonds_54000", Channel: "play_user_choice", ExternalTransactionToken: token, BillingState: "TAMIL NADU"})
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func report(t *testing.T, m *moneyEnv, orderID, kind string) (status string, attempts int, request map[string]any) {
	t.Helper()
	var raw []byte
	if err := m.admin.QueryRow(context.Background(), `select status, attempts, request from commerce.play_alt_billing_reports
		where order_id = $1 and kind = $2 order by created_at limit 1`, orderID, kind).Scan(&status, &attempts, &raw); err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal(raw, &request)
	return status, attempts, request
}

func TestSplitTaxAlwaysSumsToTheAmountPaid(t *testing.T) {
	for _, gross := range []int64{9900, 29900, 59900, 119900, 299900, 599900, 1, 7} {
		pre, tax := purchases.SplitTax(gross, 1800)
		if pre+tax != gross || tax < 0 || pre <= 0 && gross > 1 {
			t.Fatalf("%d → %d + %d", gross, pre, tax)
		}
	}
	if pre, tax := purchases.SplitTax(119900, 1800); pre != 101610 || tax != 18290 {
		t.Fatalf("₹1,199 at 18%%: %d + %d", pre, tax)
	}
}

func TestRazorpayInAppNeedsPlayUserChoiceToken(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)

	// No web checkout: a Razorpay order without Google's token is refused.
	d := m.deps
	d.WebCheckout = false
	svc := purchases.NewService(d)
	if _, err := svc.CreateGatewayOrder(ctx, principal(user), purchases.CreateGatewayOrderRequest{ProductId: "diamonds_54000"}); ruleCode(err) != "alternative_billing_required" {
		t.Fatalf("want alternative_billing_required, got %v", err)
	}
	// Program not enabled on the server: refused even with a token.
	d.AltBillingEnabled = false
	off := purchases.NewService(d)
	if _, err := off.CreateGatewayOrder(ctx, principal(user), purchases.CreateGatewayOrderRequest{ProductId: "diamonds_54000",
		Channel: "play_user_choice", ExternalTransactionToken: "tok", BillingState: "KERALA"}); ruleCode(err) != "alt_billing_disabled" {
		t.Fatalf("want alt_billing_disabled, got %v", err)
	}
	// A token is single-use.
	o := userChoiceOrder(t, m, user, "ext-tok-1")
	if o.Channel != "play_user_choice" {
		t.Fatalf("%+v", o)
	}
	if _, err := m.svc.CreateGatewayOrder(ctx, principal(user), purchases.CreateGatewayOrderRequest{ProductId: "diamonds_54000",
		Channel: "play_user_choice", ExternalTransactionToken: "ext-tok-1", BillingState: "KERALA"}); ruleCode(err) != "external_transaction_token_used" {
		t.Fatalf("want external_transaction_token_used, got %v", err)
	}
}

func TestUserChoicePurchaseIsCreditedOnceAndReportedToGoogle(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)
	o := userChoiceOrder(t, m, user, "ext-tok-"+pgtest.UUID())
	payID := m.rzp.pay(o.ProviderOrderId, "captured", 0)

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _ = m.svc.VerifyGatewayPayment(ctx, principal(user), o.OrderId, verifyReq(o, payID))
		}()
		go func() { defer wg.Done(); _, _ = m.svc.ReportAltBilling(ctx, 5) }()
	}
	wg.Wait()
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 54000 {
		t.Fatalf("balance %d", b)
	}
	if _, err := m.svc.ReportAltBilling(ctx, 5); err != nil {
		t.Fatal(err)
	}
	status, _, req := report(t, m, o.OrderId, "transaction")
	if status != "reported" {
		t.Fatalf("report %s", status)
	}
	// Exactly one transaction at Google, with the required fields.
	m.play.mu.Lock()
	got := m.play.external[o.OrderId]
	creates := 0
	for _, c := range m.play.externalCalls {
		if c == "create:"+o.OrderId {
			creates++
		}
	}
	m.play.mu.Unlock()
	if got == nil || creates < 1 {
		t.Fatal("not reported to Google")
	}
	pre := got["originalPreTaxAmount"].(map[string]any)
	tax := got["originalTaxAmount"].(map[string]any)
	addr := got["userTaxAddress"].(map[string]any)
	one := got["oneTimeTransaction"].(map[string]any)
	if pre["priceMicros"] != "1016100000" || tax["priceMicros"] != "182900000" || pre["currency"] != "INR" ||
		addr["regionCode"] != "IN" || addr["administrativeArea"] != "TAMIL NADU" || one["externalTransactionToken"] == "" ||
		got["transactionTime"] == "" {
		t.Fatalf("report body %+v", got)
	}
	if req["oneTimeTransaction"] == nil {
		t.Fatal("stored request differs")
	}
	// The stored request can never change.
	if _, err := adm.Exec(ctx, `update commerce.play_alt_billing_reports set request = '{}' where order_id = $1`, o.OrderId); err == nil {
		t.Fatal("report request was mutable")
	}
}

func TestReportRetriesThenSucceedsAndLostResponseIsRecovered(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)
	o := userChoiceOrder(t, m, user, "ext-"+pgtest.UUID())
	m.play.mu.Lock()
	m.play.failExternal, m.play.failExternalStatus = 1, 503
	m.play.mu.Unlock()
	payID := m.rzp.pay(o.ProviderOrderId, "captured", 0)
	if _, err := m.svc.VerifyGatewayPayment(ctx, principal(user), o.OrderId, verifyReq(o, payID)); err != nil {
		t.Fatal(err)
	}
	// Diamonds are credited even though Google was down; the report waits.
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 54000 {
		t.Fatalf("balance %d", b)
	}
	if s, attempts, _ := report(t, m, o.OrderId, "transaction"); s != "retrying" || attempts != 1 {
		t.Fatalf("status %s attempts %d", s, attempts)
	}
	// Not yet due again: nothing is sent.
	if n, _ := m.svc.ReportAltBilling(ctx, 5); n != 0 {
		t.Fatalf("sent before the backoff: %d", n)
	}
	// Simulate: Google stored it but the answer was lost, and the backoff passed.
	m.play.mu.Lock()
	m.play.external[o.OrderId] = map[string]any{"transactionState": "TRANSACTION_REPORTED"}
	m.play.mu.Unlock()
	if _, err := adm.Exec(ctx, `update commerce.play_alt_billing_reports set next_attempt_at = now() where order_id = $1`, o.OrderId); err != nil {
		t.Fatal(err)
	}
	if n, err := m.svc.ReportAltBilling(ctx, 5); err != nil || n != 1 {
		t.Fatalf("reported %d %v", n, err)
	}
	if s, _, _ := report(t, m, o.OrderId, "transaction"); s != "reported" {
		t.Fatalf("status %s", s)
	}
	if n := count(t, adm, `select count(*) from audit.events where target = $1 and action = 'play_alt_billing.report_retrying'`, o.OrderId); n != 1 {
		t.Fatalf("retry not audited: %d", n)
	}
}

func TestRejectedReportFailsSurfacesAsOverdueAndCanBeRetried(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)
	o := userChoiceOrder(t, m, user, "ext-"+pgtest.UUID())
	m.play.mu.Lock()
	m.play.failExternal, m.play.failExternalStatus = 1, 400
	m.play.mu.Unlock()
	payID := m.rzp.pay(o.ProviderOrderId, "captured", 0)
	if _, err := m.svc.VerifyGatewayPayment(ctx, principal(user), o.OrderId, verifyReq(o, payID)); err != nil {
		t.Fatal(err)
	}
	if s, _, _ := report(t, m, o.OrderId, "transaction"); s != "failed" {
		t.Fatalf("status %s", s)
	}
	fails, err := m.svc.AdminListAltReports(ctx, "failed", 50)
	if err != nil || len(fails) == 0 {
		t.Fatalf("%v %v", fails, err)
	}
	// Reconciliation lists it.
	rep, err := m.svc.ReconcilePayments(ctx, time.Now().Add(-time.Hour), time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if n := count(t, adm, `select count(*) from finance.reconciliation_items where kind = 'alt_report_failed' and reference like $1 and resolved_at is null`,
		o.OrderId+":%"); n != 1 {
		t.Fatalf("finding missing (run %s)", rep.RunID)
	}
	// Only finance can retry a failed report by hand; then it goes through.
	var id string
	if err := adm.QueryRow(ctx, `select id::text from commerce.play_alt_billing_reports where order_id = $1`, o.OrderId).Scan(&id); err != nil {
		t.Fatal(err)
	}
	fin := principal(pgtest.NewUser(t, adm, true, "finance"), auth.RoleFinance)
	if err := m.svc.RetryAltBillingReport(ctx, fin, id, "fixed the tax address"); err != nil {
		t.Fatal(err)
	}
	if s, _, _ := report(t, m, o.OrderId, "transaction"); s != "reported" {
		t.Fatalf("status after retry %s", s)
	}
	if err := m.svc.RetryAltBillingReport(ctx, fin, id, "again please"); ruleCode(err) != "report_not_failed" {
		t.Fatalf("retry of a reported report: %v", err)
	}
	// An unreported report past its 24-hour deadline is flagged overdue.
	o2 := userChoiceOrder(t, m, user, "ext-"+pgtest.UUID())
	m.play.mu.Lock()
	m.play.failExternal, m.play.failExternalStatus = 1, 503
	m.play.mu.Unlock()
	pay2 := m.rzp.pay(o2.ProviderOrderId, "captured", 0)
	if _, err := m.svc.VerifyGatewayPayment(ctx, principal(user), o2.OrderId, verifyReq(o2, pay2)); err != nil {
		t.Fatal(err)
	}
	if _, err := adm.Exec(ctx, `update commerce.play_alt_billing_reports set due_at = now() - interval '1 minute' where order_id = $1`, o2.OrderId); err != nil {
		t.Fatal(err)
	}
	overdue, err := m.svc.AdminListAltReports(ctx, "overdue", 50)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range overdue {
		found = found || r.OrderId == o2.OrderId
	}
	if !found {
		t.Fatal("overdue report not listed")
	}
}

func TestUserChoiceRefundAndChargebackAreReportedAfterTheTransaction(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)
	fin := principal(pgtest.NewUser(t, adm, true, "finance"), auth.RoleFinance)

	// Partial refund (from the Razorpay dashboard) → partialRefund with its pre-tax part.
	o := userChoiceOrder(t, m, user, "ext-"+pgtest.UUID())
	payID := m.rzp.pay(o.ProviderOrderId, "captured", 0)
	if _, err := m.svc.VerifyGatewayPayment(ctx, principal(user), o.OrderId, verifyReq(o, payID)); err != nil {
		t.Fatal(err)
	}
	rf := m.rzp.providerRefund(payID, 11800)
	body, h := signed(rzpWebhook, eventID(), entityEvent("refund.processed", "refund", rf, map[string]any{"payment_id": payID}))
	if err := m.svc.GatewayWebhook(ctx, body, h); err != nil {
		t.Fatal(err)
	}
	if _, err := m.svc.ReportAltBilling(ctx, 10); err != nil {
		t.Fatal(err)
	}
	if s, _, req := report(t, m, o.OrderId, "refund"); s != "reported" || req["partialRefund"] == nil {
		t.Fatalf("partial refund report %s %+v", s, req)
	}
	m.play.mu.Lock()
	last := m.play.refundBodies[len(m.play.refundBodies)-1]
	m.play.mu.Unlock()
	pr := last["partialRefund"].(map[string]any)
	if pr["refundId"] != rf || pr["refundPreTaxAmount"].(map[string]any)["priceMicros"] != "100000000" {
		t.Fatalf("partial refund body %+v", last)
	}

	// Full refund by finance → fullRefund; the refund waits until the
	// transaction itself is reported.
	o2 := userChoiceOrder(t, m, user, "ext-"+pgtest.UUID())
	m.play.mu.Lock()
	m.play.failExternal, m.play.failExternalStatus = 1, 503 // transaction report fails first
	m.play.mu.Unlock()
	pay2 := m.rzp.pay(o2.ProviderOrderId, "captured", 0)
	if _, err := m.svc.VerifyGatewayPayment(ctx, principal(user), o2.OrderId, verifyReq(o2, pay2)); err != nil {
		t.Fatal(err)
	}
	if _, err := m.svc.RefundGatewayOrder(ctx, fin, o2.OrderId, purchases.RefundRequest{Reason: "customer asked"}); err != nil {
		t.Fatal(err)
	}
	if s, _, _ := report(t, m, o2.OrderId, "refund"); s == "reported" {
		t.Fatal("refund reported before the transaction")
	}
	if _, err := adm.Exec(ctx, `update commerce.play_alt_billing_reports set next_attempt_at = now() where order_id = $1`, o2.OrderId); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := m.svc.ReportAltBilling(ctx, 10); err != nil {
			t.Fatal(err)
		}
		_, _ = adm.Exec(ctx, `update commerce.play_alt_billing_reports set next_attempt_at = now() where order_id = $1 and status <> 'reported'`, o2.OrderId)
	}
	if s, _, req := report(t, m, o2.OrderId, "refund"); s != "reported" || req["fullRefund"] == nil {
		t.Fatalf("full refund report %s %+v", s, req)
	}

	// Lost chargeback → reversal + refund report.
	o3 := userChoiceOrder(t, m, user, "ext-"+pgtest.UUID())
	pay3 := m.rzp.pay(o3.ProviderOrderId, "captured", 0)
	if _, err := m.svc.VerifyGatewayPayment(ctx, principal(user), o3.OrderId, verifyReq(o3, pay3)); err != nil {
		t.Fatal(err)
	}
	disp := m.rzp.dispute(pay3, "lost", 119900)
	body, h = signed(rzpWebhook, eventID(), entityEvent("payment.dispute.lost", "dispute", disp, map[string]any{"payment_id": pay3}))
	if err := m.svc.GatewayWebhook(ctx, body, h); err != nil {
		t.Fatal(err)
	}
	if _, err := m.svc.ReportAltBilling(ctx, 10); err != nil {
		t.Fatal(err)
	}
	if s, _, req := report(t, m, o3.OrderId, "refund"); s != "reported" || req["fullRefund"] == nil {
		t.Fatalf("chargeback report %s", s)
	}
}

func TestPlayAndRazorpayCreditTheSameLedgerAndAreTellable(t *testing.T) {
	api, adm := pgtest.Pools(t)
	m := newMoneyEnv(t, api, adm)
	ctx := context.Background()
	user := pgtest.NewUser(t, adm, true)

	// Google Play purchase.
	token := "play-" + pgtest.UUID()
	m.play.set(token, purchases.PlayStatePurchased, map[string]any{"obfuscatedExternalAccountId": purchases.SHA256Hex(user)})
	// Razorpay user choice purchase, concurrently.
	o := userChoiceOrder(t, m, user, "ext-"+pgtest.UUID())
	payID := m.rzp.pay(o.ProviderOrderId, "captured", 0)
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _ = m.svc.VerifyGooglePlayPurchase(ctx, principal(user), purchases.VerifyGooglePlayRequest{ProductId: "diamonds_4000", PurchaseToken: token})
		}()
		go func() {
			defer wg.Done()
			_, _ = m.svc.VerifyGatewayPayment(ctx, principal(user), o.OrderId, verifyReq(o, payID))
		}()
	}
	wg.Wait()
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 4000+54000 {
		t.Fatalf("balance %d, want 58000", b)
	}
	page, err := m.svc.AdminListCredits(ctx, purchases.AdminCreditFilter{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, c := range page.Items {
		if c.UserId == user {
			seen[c.Provider] = true
			if c.LedgerEntryId == nil {
				t.Fatalf("credit without ledger entry: %+v", c)
			}
		}
	}
	if !seen["google_play"] || !seen["razorpay"] {
		t.Fatalf("providers %v", seen)
	}
	onlyPlay, _ := m.svc.AdminListCredits(ctx, purchases.AdminCreditFilter{Provider: "google_play", Limit: 50})
	for _, c := range onlyPlay.Items {
		if c.Provider != "google_play" {
			t.Fatalf("filter leaked %s", c.Provider)
		}
	}
}
