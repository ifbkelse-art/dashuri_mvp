//go:build integration

package postgres_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"dashuri/backend/internal/adapters/postgres"
	"dashuri/backend/internal/modules/economy"
	"dashuri/backend/internal/modules/ledger"
	"dashuri/backend/internal/modules/payouts"
	"dashuri/backend/internal/platform/auth"
	"dashuri/backend/internal/platform/clock"
	"dashuri/backend/internal/platform/db"
	"dashuri/backend/internal/testsupport/pgtest"
)

type payoutEnv struct {
	api, adm *pgxpool.Pool
	rzp      *fakeRazorpay
	svc      *payouts.Service
	fin      auth.Principal
}

func newPayoutEnv(t *testing.T) *payoutEnv {
	t.Helper()
	api, adm := pgtest.Pools(t)
	e := &payoutEnv{api: api, adm: adm, rzp: newFakeRazorpay(t)}
	e.svc = payouts.NewService(payouts.Deps{Rules: economy.Founder(), Repo: postgres.PayoutsRepo{Pool: api, Tx: db.TxManager{Pool: api}},
		Provider: e.rzp.payoutsClient(), Enabled: true, Clock: clock.System{}})
	e.fin = principal(pgtest.NewUser(t, adm, true, "finance"), auth.RoleFinance)
	return e
}

// approvedHost creates an approved, KYC-verified host with `beans` available.
func (e *payoutEnv) approvedHost(t *testing.T, beans int64) auth.Principal {
	t.Helper()
	ctx := context.Background()
	host := pgtest.NewUser(t, e.adm, true, "customer", "host")
	if _, err := e.adm.Exec(ctx, `insert into hosting.hosts (user_id, state, kyc_state) values ($1, 'approved', 'approved')`, host); err != nil {
		t.Fatal(err)
	}
	store := postgres.LedgerStore{Pool: e.api}
	id, _, err := store.Post(ctx, ledger.FreeCallCompensation(pgtest.UUID(), host, beans, "2026-11-17-founder", time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Post(ctx, ledger.BeanRelease(host, id, beans, time.Now())); err != nil {
		t.Fatal(err)
	}
	return principal(host, auth.RoleCustomer, auth.RoleHost)
}

// verifiedMethod adds a bank account and has finance approve the name.
func (e *payoutEnv) verifiedMethod(t *testing.T, host auth.Principal) {
	t.Helper()
	ctx := context.Background()
	m, err := e.svc.SetPayoutMethod(ctx, host, payouts.PayoutMethodRequest{Method: "bank_account", HolderName: "Asha Kumari",
		AccountNumber: "123456789012", IFSC: "HDFC0001234"})
	if err != nil || m.ValidationStatus != "completed" || m.Verified || *m.AccountLast4 != "9012" {
		t.Fatalf("%+v %v", m, err)
	}
	if _, err := e.svc.ReviewBeneficiary(ctx, e.fin, host.UserID, payouts.BeneficiaryReviewRequest{Decision: "approve", Note: "name matches PAN"}); err != nil {
		t.Fatal(err)
	}
}

func (e *payoutEnv) providerSays(t *testing.T, w string, status string, extra map[string]any) {
	t.Helper()
	var payoutID string
	if err := e.adm.QueryRow(context.Background(), `select provider_payout_id from payouts.payout_attempts where withdrawal_id = $1
		order by created_at desc limit 1`, w).Scan(&payoutID); err != nil {
		t.Fatal(err)
	}
	kv := map[string]any{"status": status}
	for k, v := range extra {
		kv[k] = v
	}
	e.rzp.set(e.rzp.payouts, payoutID, kv)
	body, h := signed(rzpxWebhook, eventID(), entityEvent("payout."+status, "payout", payoutID, nil))
	if err := e.svc.ProviderWebhook(context.Background(), body, h); err != nil {
		t.Fatal(err)
	}
}

func (e *payoutEnv) status(t *testing.T, w string) string {
	t.Helper()
	var s string
	if err := e.adm.QueryRow(context.Background(), `select status from payouts.withdrawals where id = $1`, w).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPayoutHappyPathAndNoAccountNumberStored(t *testing.T) {
	e := newPayoutEnv(t)
	ctx := context.Background()
	host := e.approvedHost(t, 250000)

	if _, err := e.svc.RequestWithdrawal(ctx, host, payouts.WithdrawalRequest{Beans: 200000}); ruleCode(err) != "payout_method_missing" {
		t.Fatalf("want payout_method_missing, got %v", err)
	}
	// Method added and validated, but the name is not yet reviewed: still not usable.
	if _, err := e.svc.SetPayoutMethod(ctx, host, payouts.PayoutMethodRequest{Method: "bank_account", HolderName: "Asha Kumari",
		AccountNumber: "123456789012", IFSC: "HDFC0001234"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.RequestWithdrawal(ctx, host, payouts.WithdrawalRequest{Beans: 200000}); ruleCode(err) != "payout_method_missing" {
		t.Fatalf("unreviewed method accepted: %v", err)
	}
	// Staff cannot review their own payout method.
	if _, err := e.svc.ReviewBeneficiary(ctx, principal(host.UserID, auth.RoleFinance), host.UserID,
		payouts.BeneficiaryReviewRequest{Decision: "approve", Note: "my own account"}); ruleCode(err) != "own_withdrawal" {
		t.Fatalf("self review: %v", err)
	}
	if _, err := e.svc.ReviewBeneficiary(ctx, e.fin, host.UserID, payouts.BeneficiaryReviewRequest{Decision: "approve", Note: "name matches PAN"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.RequestWithdrawal(ctx, host, payouts.WithdrawalRequest{Beans: 300000}); ruleCode(err) != "insufficient_available_beans" {
		t.Fatalf("over-withdrawal: %v", err)
	}
	w, err := e.svc.RequestWithdrawal(ctx, host, payouts.WithdrawalRequest{Beans: 200000})
	if err != nil || w.AmountPaise != economy.Founder().PaiseForBeans(200000) || w.Status != "requested" {
		t.Fatalf("%+v %v", w, err)
	}
	if a, p := balance(t, e.api, host.UserID, ledger.UserBeanAvailable), balance(t, e.api, host.UserID, ledger.UserBeanPayoutPending); a != 50000 || p != 200000 {
		t.Fatalf("available=%d pending=%d", a, p)
	}
	// The host cannot approve their own withdrawal even with the finance role.
	if _, err := e.svc.ApproveWithdrawal(ctx, principal(host.UserID, auth.RoleFinance), w.Id, payouts.ReviewRequest{}); ruleCode(err) != "own_withdrawal" {
		t.Fatalf("self approval: %v", err)
	}
	d, err := e.svc.ApproveWithdrawal(ctx, e.fin, w.Id, payouts.ReviewRequest{Note: "ok"})
	if err != nil || d.Withdrawal.Status != "processing" || len(d.Attempts) != 1 || d.Attempts[0].Status != "processing" ||
		d.Attempts[0].AmountPaise != w.AmountPaise || d.Attempts[0].Mode != "IMPS" {
		t.Fatalf("%+v %v", d, err)
	}
	// Approving twice does nothing.
	if _, err := e.svc.ApproveWithdrawal(ctx, e.fin, w.Id, payouts.ReviewRequest{}); ruleCode(err) != "withdrawal_state" {
		t.Fatalf("double approval: %v", err)
	}
	e.providerSays(t, w.Id, "processed", map[string]any{"utr": "UTR123"})
	e.providerSays(t, w.Id, "processed", map[string]any{"utr": "UTR123"}) // replayed webhook
	if s := e.status(t, w.Id); s != "paid" {
		t.Fatalf("status %s", s)
	}
	if p := balance(t, e.api, host.UserID, ledger.UserBeanPayoutPending); p != 0 {
		t.Fatalf("pending %d", p)
	}
	if n := count(t, e.adm, `select count(*) from ledger.journal_entries where entry_type = 'payout_paid' and reference = $1`, w.Id); n != 1 {
		t.Fatalf("paid entries %d", n)
	}
	// Late "processing" snapshot after processed must not move it back.
	e.providerSays(t, w.Id, "processing", nil)
	if s := e.status(t, w.Id); s != "paid" {
		t.Fatalf("regressed to %s", s)
	}
	// The full account number is not stored anywhere in our database.
	if n := count(t, e.adm, `select count(*) from payouts.beneficiaries b where b::text like '%123456789012%'`); n != 0 {
		t.Fatal("account number stored in beneficiaries")
	}
	if n := count(t, e.adm, `select count(*) from audit.events e where e::text like '%123456789012%'`); n != 0 {
		t.Fatal("account number stored in audit")
	}
	rep, err := e.svc.ReconcilePayouts(ctx, time.Now().Add(-time.Hour), time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if n := count(t, e.adm, `select count(*) from finance.reconciliation_items where run_id = $1 and reference = $2`, rep.RunID, host.UserID); n != 0 {
		t.Fatalf("unexpected findings for a clean payout: %d", n)
	}
}

func TestFailedPayoutRetriedWithNewIdempotencyKey(t *testing.T) {
	e := newPayoutEnv(t)
	ctx := context.Background()
	host := e.approvedHost(t, 200000)
	e.verifiedMethod(t, host)
	w, err := e.svc.RequestWithdrawal(ctx, host, payouts.WithdrawalRequest{Beans: 200000})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ApproveWithdrawal(ctx, e.fin, w.Id, payouts.ReviewRequest{}); err != nil {
		t.Fatal(err)
	}
	e.providerSays(t, w.Id, "failed", map[string]any{"failure_reason": "beneficiary bank down"})
	if s := e.status(t, w.Id); s != "attention" {
		t.Fatalf("status %s", s)
	}
	if p := balance(t, e.api, host.UserID, ledger.UserBeanPayoutPending); p != 200000 {
		t.Fatalf("Beans left the reservation on failure: %d", p)
	}
	if _, err := e.svc.RetryWithdrawal(ctx, e.fin, w.Id, payouts.ReviewRequest{Note: "bank back up"}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e.adm, `select count(distinct idempotency_key) from payouts.payout_attempts where withdrawal_id = $1`, w.Id); n != 2 {
		t.Fatalf("idempotency keys %d", n)
	}
	e.providerSays(t, w.Id, "processed", nil)
	if s := e.status(t, w.Id); s != "paid" {
		t.Fatalf("status %s", s)
	}
	if n := count(t, e.adm, `select count(*) from ledger.journal_entries where entry_type = 'payout_paid' and reference = $1`, w.Id); n != 1 {
		t.Fatalf("paid entries %d", n)
	}
}

func TestReversedPayoutReturnsToReservationThenRelease(t *testing.T) {
	e := newPayoutEnv(t)
	ctx := context.Background()
	host := e.approvedHost(t, 200000)
	e.verifiedMethod(t, host)
	w, _ := e.svc.RequestWithdrawal(ctx, host, payouts.WithdrawalRequest{Beans: 200000})
	if _, err := e.svc.ApproveWithdrawal(ctx, e.fin, w.Id, payouts.ReviewRequest{}); err != nil {
		t.Fatal(err)
	}
	e.providerSays(t, w.Id, "processed", nil)
	e.providerSays(t, w.Id, "reversed", map[string]any{"failure_reason": "account closed"})
	if s := e.status(t, w.Id); s != "attention" {
		t.Fatalf("status %s", s)
	}
	if p := balance(t, e.api, host.UserID, ledger.UserBeanPayoutPending); p != 200000 {
		t.Fatalf("reversal did not restore the reservation: %d", p)
	}
	// Release needs a written reason; Beans return to available exactly once.
	if _, err := e.svc.ReleaseWithdrawal(ctx, e.fin, w.Id, payouts.ReviewRequest{Note: "host must update bank"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ReleaseWithdrawal(ctx, e.fin, w.Id, payouts.ReviewRequest{Note: "again"}); ruleCode(err) != "withdrawal_state" {
		t.Fatalf("double release: %v", err)
	}
	if a, p := balance(t, e.api, host.UserID, ledger.UserBeanAvailable), balance(t, e.api, host.UserID, ledger.UserBeanPayoutPending); a != 200000 || p != 0 {
		t.Fatalf("available=%d pending=%d", a, p)
	}
	if s := e.status(t, w.Id); s != "failed" {
		t.Fatalf("status %s", s)
	}
}

func TestLostCreateResponseRecoveredWithoutSecondPayout(t *testing.T) {
	e := newPayoutEnv(t)
	ctx := context.Background()
	host := e.approvedHost(t, 200000)
	e.verifiedMethod(t, host)
	w, _ := e.svc.RequestWithdrawal(ctx, host, payouts.WithdrawalRequest{Beans: 200000})
	e.rzp.mu.Lock()
	e.rzp.dropPayoutResponses = 1
	e.rzp.mu.Unlock()
	if _, err := e.svc.ApproveWithdrawal(ctx, e.fin, w.Id, payouts.ReviewRequest{}); err != nil {
		t.Fatal(err)
	}
	var st string
	if err := e.adm.QueryRow(ctx, `select status from payouts.payout_attempts where withdrawal_id = $1`, w.Id).Scan(&st); err != nil || st != "creating" {
		t.Fatalf("attempt %s %v", st, err)
	}
	if _, _, err := e.svc.SyncPayouts(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.adm.QueryRow(ctx, `select status from payouts.payout_attempts where withdrawal_id = $1`, w.Id).Scan(&st); err != nil || st != "processing" {
		t.Fatalf("attempt after sync %s %v", st, err)
	}
	if e.rzp.payoutCreates != 1 {
		t.Fatalf("payouts created at provider: %d", e.rzp.payoutCreates)
	}
}

func TestConcurrentWithdrawalsAndApprovalsAreSingle(t *testing.T) {
	e := newPayoutEnv(t)
	ctx := context.Background()
	host := e.approvedHost(t, 1000000)
	e.verifiedMethod(t, host)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var ids []string
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w, err := e.svc.RequestWithdrawal(ctx, host, payouts.WithdrawalRequest{Beans: 150000})
			if err == nil {
				mu.Lock()
				ids = append(ids, w.Id)
				mu.Unlock()
			} else if code := ruleCode(err); code != "withdrawal_in_progress" {
				t.Errorf("unexpected: %v", err)
			}
		}()
	}
	wg.Wait()
	if len(ids) != 1 {
		t.Fatalf("withdrawals created: %d", len(ids))
	}
	if p := balance(t, e.api, host.UserID, ledger.UserBeanPayoutPending); p != 150000 {
		t.Fatalf("pending %d", p)
	}
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = e.svc.ApproveWithdrawal(ctx, e.fin, ids[0], payouts.ReviewRequest{}) }()
	}
	wg.Wait()
	if n := count(t, e.adm, `select count(*) from payouts.payout_attempts where withdrawal_id = $1`, ids[0]); n != 1 {
		t.Fatalf("attempts %d", n)
	}
	if e.rzp.payoutCreates != 1 {
		t.Fatalf("provider payouts %d", e.rzp.payoutCreates)
	}
}

func TestRejectAndCancelReleaseBeans(t *testing.T) {
	e := newPayoutEnv(t)
	ctx := context.Background()
	host := e.approvedHost(t, 200000)
	e.verifiedMethod(t, host)
	w, _ := e.svc.RequestWithdrawal(ctx, host, payouts.WithdrawalRequest{Beans: 200000})
	if _, err := e.svc.RejectWithdrawal(ctx, e.fin, w.Id, payouts.ReviewRequest{Note: "fraud review"}); err != nil {
		t.Fatal(err)
	}
	if a := balance(t, e.api, host.UserID, ledger.UserBeanAvailable); a != 200000 {
		t.Fatalf("available %d", a)
	}
	w2, err := e.svc.RequestWithdrawal(ctx, host, payouts.WithdrawalRequest{Beans: 100000})
	if err != nil {
		t.Fatal(err)
	}
	// Payout method cannot change while a withdrawal is open.
	if _, err := e.svc.SetPayoutMethod(ctx, host, payouts.PayoutMethodRequest{Method: "vpa", HolderName: "Asha Kumari", VPA: "asha@okaxis"}); ruleCode(err) != "withdrawal_in_progress" {
		t.Fatalf("method change during withdrawal: %v", err)
	}
	if _, err := e.svc.CancelWithdrawal(ctx, principal(pgtest.NewUser(t, e.adm, true, "customer", "host"), auth.RoleHost), w2.Id); ruleCode(err) != "not_found" {
		t.Fatalf("other host cancelled: %v", err)
	}
	if _, err := e.svc.CancelWithdrawal(ctx, host, w2.Id); err != nil {
		t.Fatal(err)
	}
	if a, p := balance(t, e.api, host.UserID, ledger.UserBeanAvailable), balance(t, e.api, host.UserID, ledger.UserBeanPayoutPending); a != 200000 || p != 0 {
		t.Fatalf("available=%d pending=%d", a, p)
	}
	rep, err := e.svc.ReconcilePayouts(ctx, time.Now().Add(-time.Hour), time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if n := count(t, e.adm, `select count(*) from finance.reconciliation_items where run_id = $1 and kind = 'pending_balance_mismatch' and reference = $2`,
		rep.RunID, host.UserID); n != 0 {
		t.Fatal("reservation invariant broken")
	}
}

func TestPayoutWebhookSignatureAndValidationFailure(t *testing.T) {
	e := newPayoutEnv(t)
	ctx := context.Background()
	body, h := signed(rzpWebhook, eventID(), entityEvent("payout.processed", "payout", "pout_x", nil)) // Payments secret, not X
	if err := e.svc.ProviderWebhook(ctx, body, h); err == nil {
		t.Fatal("payout webhook accepted with the wrong secret")
	}
	host := e.approvedHost(t, 200000)
	e.rzp.mu.Lock()
	e.rzp.validationResult = map[string]any{"status": "completed", "account_status": "invalid", "registered_name": nil}
	e.rzp.mu.Unlock()
	if _, err := e.svc.SetPayoutMethod(ctx, host, payouts.PayoutMethodRequest{Method: "vpa", HolderName: "Asha Kumari", VPA: "asha@okaxis"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ReviewBeneficiary(ctx, e.fin, host.UserID, payouts.BeneficiaryReviewRequest{Decision: "approve", Note: "looks fine"}); ruleCode(err) != "validation_incomplete" {
		t.Fatalf("approved an invalid account: %v", err)
	}
	m, err := e.svc.GetPayoutMethod(ctx, host)
	if err != nil || m.Verified || !strings.HasPrefix(*m.VPA, "as****@") {
		t.Fatalf("%+v %v", m, err)
	}
}

func TestPayoutsDisabledMoveNothing(t *testing.T) {
	e := newPayoutEnv(t)
	host := e.approvedHost(t, 200000)
	off := payouts.NewService(payouts.Deps{Rules: economy.Founder(), Repo: postgres.PayoutsRepo{Pool: e.api, Tx: db.TxManager{Pool: e.api}}, Enabled: false})
	if _, err := off.SetPayoutMethod(context.Background(), host, payouts.PayoutMethodRequest{Method: "vpa", HolderName: "Asha", VPA: "a@b"}); ruleCode(err) != "payouts_not_enabled" {
		t.Fatalf("%v", err)
	}
	if e.rzp.payoutCreates != 0 || len(e.rzp.contacts) != 0 {
		t.Fatal("provider called while disabled")
	}
}
