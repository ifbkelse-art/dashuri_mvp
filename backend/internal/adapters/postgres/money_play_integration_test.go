//go:build integration

package postgres_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"dashuri/backend/internal/adapters/postgres"
	"dashuri/backend/internal/modules/ledger"
	"dashuri/backend/internal/modules/purchases"
	"dashuri/backend/internal/platform/apperr"
	"dashuri/backend/internal/testsupport/pgtest"
)

func TestPlayPurchaseCreditedOnceUnderConcurrency(t *testing.T) {
	api, admin := pgtest.Pools(t)
	m := newMoneyEnv(t, api, admin)
	user := pgtest.NewUser(t, admin, true)
	token := "tok" + pgtest.UUID()[:8]
	m.play.set(token, 0, map[string]any{"obfuscatedExternalAccountId": purchases.SHA256Hex(user)})

	var wg sync.WaitGroup
	results := make([]purchases.PurchaseVerification, 10)
	errs := make([]error, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errs[i] = m.svc.VerifyGooglePlayPurchase(context.Background(), principal(user),
				purchases.VerifyGooglePlayRequest{ProductId: "diamonds_5570", PurchaseToken: token})
		}(i)
	}
	wg.Wait()
	for i := range results {
		if errs[i] != nil || results[i].Status != "credited" || results[i].DiamondsCredited != 5570 || results[i].PurchaseId != results[0].PurchaseId {
			t.Fatalf("verify %d: %+v %v", i, results[i], errs[i])
		}
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 5570 {
		t.Fatalf("balance %d, want 5570", b)
	}
	hash := purchases.SHA256Hex(token)
	if n := count(t, admin, `select count(*) from ledger.journal_entries where idempotency_key = $1`, "purchase_credit:"+hash); n != 1 {
		t.Fatalf("%d credit entries", n)
	}
	if n := count(t, admin, `select count(*) from commerce.purchases where purchase_token_hash = $1 and state = 'credited' and rail = 'google_play'`, hash); n != 1 {
		t.Fatalf("%d purchase rows", n)
	}
	if xp := count(t, admin, `select coalesce(sum(xp_delta),0) from ledger.xp_events where user_id = $1`, user); xp != 8*5570 {
		t.Fatalf("xp %d, want 8 × 5570", xp)
	}
	m.play.mu.Lock()
	acks := m.play.acks[token]
	m.play.mu.Unlock()
	if acks < 1 {
		t.Fatal("purchase was not acknowledged")
	}
}

func TestPlayTokenReusedByAnotherAccountRefused(t *testing.T) {
	api, admin := pgtest.Pools(t)
	m := newMoneyEnv(t, api, admin)
	a, b := pgtest.NewUser(t, admin, true), pgtest.NewUser(t, admin, true)
	token := "tok" + pgtest.UUID()[:8]
	m.play.set(token, 0, map[string]any{"obfuscatedExternalAccountId": purchases.SHA256Hex(a)})
	ctx := context.Background()
	if _, err := m.svc.VerifyGooglePlayPurchase(ctx, principal(a), purchases.VerifyGooglePlayRequest{ProductId: "diamonds_5570", PurchaseToken: token}); err != nil {
		t.Fatal(err)
	}
	_, err := m.svc.VerifyGooglePlayPurchase(ctx, principal(b), purchases.VerifyGooglePlayRequest{ProductId: "diamonds_5570", PurchaseToken: token})
	if ruleCode(err) != "purchase_already_used_by_other_account" {
		t.Fatalf("want purchase_already_used_by_other_account, got %v", err)
	}
	if balance(t, api, b, ledger.UserDiamondPurchased) != 0 || balance(t, api, a, ledger.UserDiamondPurchased) != 5570 {
		t.Fatal("balances changed")
	}
	// Obfuscated account id bound to another user is refused before crediting.
	tok2 := "tok" + pgtest.UUID()[:8]
	m.play.set(tok2, 0, map[string]any{"obfuscatedExternalAccountId": purchases.SHA256Hex(a)})
	_, err = m.svc.VerifyGooglePlayPurchase(ctx, principal(b), purchases.VerifyGooglePlayRequest{ProductId: "diamonds_5570", PurchaseToken: tok2})
	if ruleCode(err) != "purchase_already_used_by_other_account" {
		t.Fatalf("obfuscated mismatch: %v", err)
	}
	// Unknown product and invalid token.
	if _, err := m.svc.VerifyGooglePlayPurchase(ctx, principal(b), purchases.VerifyGooglePlayRequest{ProductId: "nope", PurchaseToken: tok2}); ruleCode(err) != "product_unknown" {
		t.Fatalf("unknown product: %v", err)
	}
	if _, err := m.svc.VerifyGooglePlayPurchase(ctx, principal(b), purchases.VerifyGooglePlayRequest{ProductId: "diamonds_5570", PurchaseToken: "unknown-token"}); ruleCode(err) != "purchase_token_invalid" {
		t.Fatalf("invalid token: %v", err)
	}
	// No credentials → 503 play_not_configured.
	d := m.deps
	d.Play = nil
	if _, err := purchases.NewService(d).VerifyGooglePlayPurchase(ctx, principal(b), purchases.VerifyGooglePlayRequest{ProductId: "diamonds_5570", PurchaseToken: tok2}); ruleCode(err) != "play_not_configured" {
		t.Fatalf("no play: %v", err)
	}
}

func TestPlayPendingPurchaseNotCreditedUntilRTDN(t *testing.T) {
	api, admin := pgtest.Pools(t)
	m := newMoneyEnv(t, api, admin)
	user := pgtest.NewUser(t, admin, true)
	token := "tok" + pgtest.UUID()[:8]
	m.play.set(token, 2, map[string]any{"obfuscatedExternalAccountId": purchases.SHA256Hex(user)})
	ctx := context.Background()
	res, err := m.svc.VerifyGooglePlayPurchase(ctx, principal(user), purchases.VerifyGooglePlayRequest{ProductId: "diamonds_14400", PurchaseToken: token})
	if err != nil || res.Status != "pending" || res.DiamondsCredited != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 0 {
		t.Fatalf("pending purchase credited: %d", b)
	}
	// Payment completes; RTDN ONE_TIME_PRODUCT_PURCHASED credits it.
	m.play.set(token, 0, map[string]any{"obfuscatedExternalAccountId": purchases.SHA256Hex(user)})
	msg := pgtest.UUID()
	if err := m.rtdn(t, msg, map[string]any{"oneTimeProductNotification": map[string]any{"notificationType": 1, "purchaseToken": token, "sku": "diamonds_14400"}}); err != nil {
		t.Fatal(err)
	}
	if err := m.rtdn(t, msg, map[string]any{"oneTimeProductNotification": map[string]any{"notificationType": 1, "purchaseToken": token, "sku": "diamonds_14400"}}); err != nil {
		t.Fatal(err)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 14400 {
		t.Fatalf("late credit balance %d", b)
	}
	if n := count(t, admin, `select count(*) from commerce.play_notifications where message_id = $1`, msg); n != 1 {
		t.Fatalf("notification rows %d", n)
	}
	// A bad OIDC token is refused.
	if err := m.svc.GooglePlayNotification(ctx, []byte(`{}`), map[string]string{"Authorization": "Bearer x.y.z"}); ruleCode(err) != "unauthenticated" {
		t.Fatalf("bad push token: %v", err)
	}
}

func TestVoidedPurchaseReversesOnlyUnspent(t *testing.T) {
	api, admin := pgtest.Pools(t)
	m := newMoneyEnv(t, api, admin)
	ctx := context.Background()
	user := pgtest.NewUser(t, admin, true)
	host := pgtest.NewUser(t, admin, true, "customer", "host")
	token := "tok" + pgtest.UUID()[:8]
	m.play.set(token, 0, map[string]any{"obfuscatedExternalAccountId": purchases.SHA256Hex(user)})
	res, err := m.svc.VerifyGooglePlayPurchase(ctx, principal(user), purchases.VerifyGooglePlayRequest{ProductId: "diamonds_5570", PurchaseToken: token})
	if err != nil {
		t.Fatal(err)
	}
	// Spend 3,000 of the 4,000 Diamonds on a call.
	settle, _ := ledger.CallSettlement(ledger.CallCharge{CallID: pgtest.UUID(), CustomerID: user, HostID: host, FromPurchased: 3000,
		HostBeans: 1799, RuleSetVersion: "2026-11-17-founder", At: time.Now()})
	if _, _, err := (postgres.LedgerStore{Pool: api}).Post(ctx, settle); err != nil {
		t.Fatal(err)
	}
	msg := pgtest.UUID()
	if err := m.rtdn(t, msg, map[string]any{"voidedPurchaseNotification": map[string]any{"purchaseToken": token, "orderId": "GPA." + token, "productType": 2, "refundType": 1}}); err != nil {
		t.Fatal(err)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 0 {
		t.Fatalf("balance after reversal %d, want 0", b)
	}
	var removed, unrecovered int64
	var state string
	if err := admin.QueryRow(ctx, `select state, reversed_diamonds, unrecovered_diamonds from commerce.purchases where id = $1`, res.PurchaseId).
		Scan(&state, &removed, &unrecovered); err != nil {
		t.Fatal(err)
	}
	if state != "reversed" || removed != 2570 || unrecovered != 3000 {
		t.Fatalf("state=%s removed=%d unrecovered=%d", state, removed, unrecovered)
	}
	if xp := count(t, admin, `select coalesce(sum(xp_delta),0) from ledger.xp_events where user_id = $1`, user); xp != 0 {
		t.Fatalf("xp after reversal %d, want 0", xp)
	}
	// The Voided Purchases API reports the same purchase: no second reversal.
	m.play.mu.Lock()
	m.play.voided = []map[string]any{{"purchaseToken": token, "orderId": "GPA." + token, "voidedTimeMillis": "1763700000000"}}
	m.play.mu.Unlock()
	if n, err := m.svc.PollVoidedPurchases(ctx); err != nil || n != 0 {
		t.Fatalf("poll: %d %v", n, err)
	}
	if n := count(t, admin, `select count(*) from ledger.journal_entries where idempotency_key = $1`, "purchase_reversal:"+res.PurchaseId); n != 1 {
		t.Fatalf("reversal entries %d", n)
	}
	if n := count(t, admin, `select count(*) from audit.events where target = $1 and action = 'purchase.reversal_shortfall'`, res.PurchaseId); n != 1 {
		t.Fatalf("shortfall audit %d", n)
	}
}

// A refund whose purchase token does not match (for example a token in
// another format) is matched by the Play order id stored at credit time.
func TestVoidedPurchaseMatchedByOrderIDWhenTokenDiffers(t *testing.T) {
	api, admin := pgtest.Pools(t)
	m := newMoneyEnv(t, api, admin)
	ctx := context.Background()
	user := pgtest.NewUser(t, admin, true)
	token := "tok" + pgtest.UUID()[:8]
	m.play.set(token, 0, map[string]any{"obfuscatedExternalAccountId": purchases.SHA256Hex(user)})
	res, err := m.svc.VerifyGooglePlayPurchase(ctx, principal(user), purchases.VerifyGooglePlayRequest{ProductId: "diamonds_5570", PurchaseToken: token})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.rtdn(t, pgtest.UUID(), map[string]any{"voidedPurchaseNotification": map[string]any{
		"purchaseToken": "other-format-" + token, "orderId": "GPA." + token, "productType": 2, "refundType": 1}}); err != nil {
		t.Fatal(err)
	}
	var state string
	var removed int64
	if err := admin.QueryRow(ctx, `select state, reversed_diamonds from commerce.purchases where id = $1`, res.PurchaseId).Scan(&state, &removed); err != nil {
		t.Fatal(err)
	}
	if state != "reversed" || removed != 5570 {
		t.Fatalf("state=%s removed=%d, want reversed/5570", state, removed)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 0 {
		t.Fatalf("balance after reversal %d, want 0", b)
	}
}

// A refund that matches neither a token nor an order id changes nothing.
func TestVoidedPurchaseMatchingNothingChangesNothing(t *testing.T) {
	api, admin := pgtest.Pools(t)
	m := newMoneyEnv(t, api, admin)
	ctx := context.Background()
	user := pgtest.NewUser(t, admin, true)
	token := "tok" + pgtest.UUID()[:8]
	m.play.set(token, 0, map[string]any{"obfuscatedExternalAccountId": purchases.SHA256Hex(user)})
	res, err := m.svc.VerifyGooglePlayPurchase(ctx, principal(user), purchases.VerifyGooglePlayRequest{ProductId: "diamonds_5570", PurchaseToken: token})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.rtdn(t, pgtest.UUID(), map[string]any{"voidedPurchaseNotification": map[string]any{
		"purchaseToken": "unknown-" + token, "orderId": "GPA.unknown-" + token, "productType": 2, "refundType": 1}}); err != nil {
		t.Fatal(err)
	}
	var state string
	if err := admin.QueryRow(ctx, `select state from commerce.purchases where id = $1`, res.PurchaseId).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "credited" {
		t.Fatalf("state=%s, want credited", state)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 5570 {
		t.Fatalf("balance %d, want 5570", b)
	}
}

func TestPollVoidedPurchasesReversesCreditedPurchase(t *testing.T) {
	api, admin := pgtest.Pools(t)
	m := newMoneyEnv(t, api, admin)
	ctx := context.Background()
	user := pgtest.NewUser(t, admin, true)
	token := "tok" + pgtest.UUID()[:8]
	m.play.set(token, 0, map[string]any{"obfuscatedExternalAccountId": purchases.SHA256Hex(user)})
	if _, err := m.svc.VerifyGooglePlayPurchase(ctx, principal(user), purchases.VerifyGooglePlayRequest{ProductId: "diamonds_5570", PurchaseToken: token}); err != nil {
		t.Fatal(err)
	}
	m.play.mu.Lock()
	m.play.voided = []map[string]any{{"purchaseToken": token, "voidedTimeMillis": "1763700000000"}}
	m.play.mu.Unlock()
	if n, err := m.svc.PollVoidedPurchases(ctx); err != nil || n != 1 {
		t.Fatalf("poll: %d %v", n, err)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 0 {
		t.Fatalf("balance %d", b)
	}
}

// Security review finding 10: a token without the account binding is refused.
func TestPlayTokenWithoutAccountBindingRefused(t *testing.T) {
	api, admin := pgtest.Pools(t)
	m := newMoneyEnv(t, api, admin)
	user := pgtest.NewUser(t, admin, true)
	token := "tok" + pgtest.UUID()[:8]
	m.play.set(token, 0, nil)
	_, err := m.svc.VerifyGooglePlayPurchase(context.Background(), principal(user), purchases.VerifyGooglePlayRequest{ProductId: "diamonds_5570", PurchaseToken: token})
	if e := apperr.As(err); e == nil || e.Code != "purchase_already_used_by_other_account" {
		t.Fatalf("unbound token: %v", err)
	}
}

// Regression (2026-11-27): a credited purchase whose first server-side
// consume failed stayed "owned" at Google forever, because a replayed
// verification returned early without consuming. The pack could not be
// bought again. A replay now retries the consume, and still credits once.
func TestPlayReplayRetriesFailedConsumeWithoutRecrediting(t *testing.T) {
	api, admin := pgtest.Pools(t)
	m := newMoneyEnv(t, api, admin)
	user := pgtest.NewUser(t, admin, true)
	token := "tok" + pgtest.UUID()[:8]
	m.play.set(token, 0, map[string]any{"obfuscatedExternalAccountId": purchases.SHA256Hex(user)})
	m.play.mu.Lock()
	m.play.failConsume = 1
	m.play.mu.Unlock()
	ctx := context.Background()
	req := purchases.VerifyGooglePlayRequest{ProductId: "diamonds_5570", PurchaseToken: token}

	first, err := m.svc.VerifyGooglePlayPurchase(ctx, principal(user), req)
	if err != nil || first.Status != "credited" || first.DiamondsCredited != 5570 {
		t.Fatalf("first verify: %+v %v", first, err)
	}
	m.play.mu.Lock()
	acks := m.play.acks[token]
	m.play.mu.Unlock()
	if acks != 0 {
		t.Fatalf("consume should have failed once, acks=%d", acks)
	}

	again, err := m.svc.VerifyGooglePlayPurchase(ctx, principal(user), req)
	if err != nil || again.Status != "credited" || again.PurchaseId != first.PurchaseId {
		t.Fatalf("replay: %+v %v", again, err)
	}
	m.play.mu.Lock()
	acks = m.play.acks[token]
	m.play.mu.Unlock()
	if acks != 1 {
		t.Fatalf("replay did not retry the consume, acks=%d", acks)
	}
	// A third replay sees consumptionState=1 and does not consume again.
	if _, err := m.svc.VerifyGooglePlayPurchase(ctx, principal(user), req); err != nil {
		t.Fatal(err)
	}
	m.play.mu.Lock()
	acks = m.play.acks[token]
	m.play.mu.Unlock()
	if acks != 1 {
		t.Fatalf("consumed twice, acks=%d", acks)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 5570 {
		t.Fatalf("balance %d, want 5570 (credited once)", b)
	}
	// Regression (2026-11-27): the purchase row now records what was paid.
	var price int64
	var source string
	if err := admin.QueryRow(ctx, `select p.price_paise, p.price_source from commerce.purchases p
		join economy.diamond_packages k on k.product_id = p.product_id
		where p.id = $1 and p.price_paise = k.price_paise`, first.PurchaseId).Scan(&price, &source); err != nil || source != "catalogue" || price <= 0 {
		t.Fatalf("price snapshot %d %q %v", price, source, err)
	}
	if n := count(t, admin, `select count(*) from ledger.journal_entries where idempotency_key = $1`,
		"purchase_credit:"+purchases.SHA256Hex(token)); n != 1 {
		t.Fatalf("%d credit entries", n)
	}
}

// Checklist #25: a refund that arrives while the customer is in a paid call
// leaves the Diamonds held for that call. The call still settles, no balance
// goes negative, and the ledger reconciles afterwards.
func TestVoidedPurchaseDuringLiveCallKeepsReservedDiamonds(t *testing.T) {
	api, admin := pgtest.Pools(t)
	m := newMoneyEnv(t, api, admin)
	ctx := context.Background()
	user := pgtest.NewUser(t, admin, true)
	host := pgtest.NewUser(t, admin, true, "customer", "host")
	token := "tok" + pgtest.UUID()[:8]
	m.play.set(token, 0, map[string]any{"obfuscatedExternalAccountId": purchases.SHA256Hex(user)})
	res, err := m.svc.VerifyGooglePlayPurchase(ctx, principal(user), purchases.VerifyGooglePlayRequest{ProductId: "diamonds_5570", PurchaseToken: token})
	if err != nil {
		t.Fatal(err)
	}
	callID := pgtest.UUID()
	if _, err := admin.Exec(ctx, `insert into ledger.diamond_reservations (user_id, call_id, amount) values ($1, $2, 1500)`, user, callID); err != nil {
		t.Fatal(err)
	}

	if err := m.rtdn(t, pgtest.UUID(), map[string]any{"voidedPurchaseNotification": map[string]any{
		"purchaseToken": token, "orderId": "GPA." + token, "productType": 2, "refundType": 1}}); err != nil {
		t.Fatal(err)
	}
	var removed, unrecovered int64
	if err := admin.QueryRow(ctx, `select reversed_diamonds, unrecovered_diamonds from commerce.purchases where id = $1`, res.PurchaseId).
		Scan(&removed, &unrecovered); err != nil {
		t.Fatal(err)
	}
	if removed != 4070 || unrecovered != 1500 {
		t.Fatalf("removed=%d unrecovered=%d, want 4070/1500", removed, unrecovered)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 1500 {
		t.Fatalf("balance during call %d, want 1500 (held for the call)", b)
	}

	// The call ends and settles from the held Diamonds.
	settle, _ := ledger.CallSettlement(ledger.CallCharge{CallID: callID, CustomerID: user, HostID: host, FromPurchased: 1500,
		HostBeans: 899, RuleSetVersion: "2026-11-17-founder", At: time.Now()})
	if _, _, err := (postgres.LedgerStore{Pool: api}).Post(ctx, settle); err != nil {
		t.Fatalf("settlement after refund: %v", err)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 0 {
		t.Fatalf("balance after settlement %d, want 0", b)
	}

	// Ledger check, as the nightly reconcile does: every account of both
	// users matches its postings, no entry is unbalanced, nothing negative.
	if n := count(t, admin, `
		select count(*) from ledger.accounts a
		  left join ledger.balances b on b.account_id = a.id
		  left join (select account_id, sum(amount)::bigint total from ledger.postings group by account_id) p on p.account_id = a.id
		 where a.owner_user_id in ($1, $2) and coalesce(b.balance, 0) <> coalesce(p.total, 0)`, user, host); n != 0 {
		t.Fatalf("%d drifted accounts", n)
	}
	if n := count(t, admin, `
		select count(*) from (
		  select p.entry_id from ledger.postings p
		    join ledger.accounts a on a.id = p.account_id
		   where a.owner_user_id in ($1, $2)
		   group by p.entry_id) mine
		 where exists (select 1 from ledger.postings q where q.entry_id = mine.entry_id
		                group by q.entry_id, q.currency having sum(q.amount) <> 0)`, user, host); n != 0 {
		t.Fatalf("%d unbalanced entries", n)
	}
	if n := count(t, admin, `
		select count(*) from ledger.balances b join ledger.accounts a on a.id = b.account_id
		 where a.owner_user_id in ($1, $2) and b.balance < 0`, user, host); n != 0 {
		t.Fatalf("%d negative balances", n)
	}
}

// Audit P1-1: a licence-tester purchase (purchaseType 0) is refused, recorded
// as rejected and consumed, unless test credits are switched on.
func TestPlayTestPurchaseNotCreditedUnlessAllowed(t *testing.T) {
	api, admin := pgtest.Pools(t)
	m := newMoneyEnv(t, api, admin)
	user := pgtest.NewUser(t, admin, true)
	ctx := context.Background()
	token := "tok" + pgtest.UUID()[:8]
	m.play.set(token, 0, map[string]any{"obfuscatedExternalAccountId": purchases.SHA256Hex(user), "purchaseType": 0})

	_, err := m.svc.VerifyGooglePlayPurchase(ctx, principal(user), purchases.VerifyGooglePlayRequest{ProductId: "diamonds_5570", PurchaseToken: token})
	if ruleCode(err) != "test_purchase_not_credited" {
		t.Fatalf("want test_purchase_not_credited, got %v", err)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 0 {
		t.Fatalf("test purchase credited %d Diamonds", b)
	}
	hash := purchases.SHA256Hex(token)
	if n := count(t, admin, `select count(*) from commerce.purchases where purchase_token_hash = $1 and state = 'rejected'`, hash); n != 1 {
		t.Fatalf("%d rejected rows", n)
	}
	m.play.mu.Lock()
	consumed := m.play.acks[token]
	m.play.mu.Unlock()
	if consumed < 1 {
		t.Fatal("test purchase was not consumed")
	}
	// A retry is refused the same way.
	if _, err := m.svc.VerifyGooglePlayPurchase(ctx, principal(user), purchases.VerifyGooglePlayRequest{ProductId: "diamonds_5570", PurchaseToken: token}); ruleCode(err) != "test_purchase_not_credited" {
		t.Fatalf("retry: %v", err)
	}

	// A test purchase that was pending and completes later through RTDN
	// (twice: Google redelivers) is refused the same way: nothing credited.
	late := "tok" + pgtest.UUID()[:8]
	m.play.set(late, 2, map[string]any{"obfuscatedExternalAccountId": purchases.SHA256Hex(user), "purchaseType": 0})
	if res, err := m.svc.VerifyGooglePlayPurchase(ctx, principal(user), purchases.VerifyGooglePlayRequest{ProductId: "diamonds_5570", PurchaseToken: late}); err != nil || res.Status != "pending" {
		t.Fatalf("pending test purchase: %+v %v", res, err)
	}
	m.play.set(late, 0, map[string]any{"obfuscatedExternalAccountId": purchases.SHA256Hex(user), "purchaseType": 0})
	for i := 0; i < 2; i++ {
		if err := m.rtdn(t, pgtest.UUID(), map[string]any{"oneTimeProductNotification": map[string]any{"notificationType": 1, "purchaseToken": late, "sku": "diamonds_5570"}}); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, admin, `select count(*) from commerce.purchases where purchase_token_hash = $1 and state = 'rejected'`, purchases.SHA256Hex(late)); n != 1 {
		t.Fatalf("late test purchase: %d rejected rows", n)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 0 {
		t.Fatalf("late test purchase credited %d Diamonds", b)
	}

	// With test credits on (development default, or PLAY_CREDIT_TEST_PURCHASES
	// outside production), it credits.
	d := m.deps
	d.CreditTestPurchases = true
	tok2 := "tok" + pgtest.UUID()[:8]
	m.play.set(tok2, 0, map[string]any{"obfuscatedExternalAccountId": purchases.SHA256Hex(user), "purchaseType": 0})
	res, err := purchases.NewService(d).VerifyGooglePlayPurchase(ctx, principal(user), purchases.VerifyGooglePlayRequest{ProductId: "diamonds_5570", PurchaseToken: tok2})
	if err != nil || res.Status != "credited" || res.DiamondsCredited != 5570 {
		t.Fatalf("allowed test purchase: %+v %v", res, err)
	}
}

// Audit P1-3: a purchase of a pack that no longer sells (Google already
// charged the customer) is still credited; new orders for it are refused.
func TestPlayPurchaseOfRetiredPackStillCredited(t *testing.T) {
	api, admin := pgtest.Pools(t)
	m := newMoneyEnv(t, api, admin)
	user := pgtest.NewUser(t, admin, true)
	ctx := context.Background()
	// A pack of its own, so retiring it touches no other test.
	pack := "diamonds_retire_" + pgtest.UUID()[:8]
	if _, err := admin.Exec(ctx, `insert into economy.diamond_packages (product_id, diamonds, direct_diamonds, active, sort_order, price_paise, label)
		values ($1, 4000, 4700, true, 99, 10000, 'Retire test')`, pack); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), `update economy.diamond_packages set active = false where product_id = $1`, pack)
	})
	owner := map[string]any{"obfuscatedExternalAccountId": purchases.SHA256Hex(user)}

	// Reported while the pack sells: Google says pending (slow UPI, cash).
	token := "tok" + pgtest.UUID()[:8]
	m.play.set(token, 2, owner)
	res, err := m.svc.VerifyGooglePlayPurchase(ctx, principal(user), purchases.VerifyGooglePlayRequest{ProductId: pack, PurchaseToken: token})
	if err != nil || res.Status != "pending" {
		t.Fatalf("pending: %+v %v", res, err)
	}
	if _, err := admin.Exec(ctx, `update economy.diamond_packages set active = false where product_id = $1`, pack); err != nil {
		t.Fatal(err)
	}

	// The payment completes after the pack was retired: RTDN credits it,
	// and a duplicate RTDN and the app's own retry credit nothing more.
	m.play.set(token, 0, owner)
	rtdn := map[string]any{"oneTimeProductNotification": map[string]any{"notificationType": 1, "purchaseToken": token, "sku": pack}}
	for i := 0; i < 2; i++ {
		if err := m.rtdn(t, pgtest.UUID(), rtdn); err != nil {
			t.Fatal(err)
		}
	}
	if res, err := m.svc.VerifyGooglePlayPurchase(ctx, principal(user), purchases.VerifyGooglePlayRequest{ProductId: pack, PurchaseToken: token}); err != nil || res.Status != "credited" {
		t.Fatalf("app retry: %+v %v", res, err)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 4000 {
		t.Fatalf("balance %d, want 4000 exactly once", b)
	}

	// A new purchase of the retired pack is refused and never credited.
	fresh := "tok" + pgtest.UUID()[:8]
	m.play.set(fresh, 0, owner)
	if _, err := m.svc.VerifyGooglePlayPurchase(ctx, principal(user), purchases.VerifyGooglePlayRequest{ProductId: pack, PurchaseToken: fresh}); err == nil {
		t.Fatal("new purchase of a retired pack accepted")
	}
	if n := count(t, admin, `select count(*) from commerce.purchases where purchase_token_hash = $1`, purchases.SHA256Hex(fresh)); n != 0 {
		t.Fatalf("retired-pack purchase recorded (%d rows)", n)
	}
	if b := balance(t, api, user, ledger.UserDiamondPurchased); b != 4000 {
		t.Fatalf("balance %d after refused purchase", b)
	}
	list, err := m.svc.ListDiamondPackages(ctx, principal(user))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list.Items {
		if p.ProductId == pack {
			t.Fatal("retired pack listed")
		}
	}
}
