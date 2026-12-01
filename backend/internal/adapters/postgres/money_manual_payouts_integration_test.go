//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"dashuri/backend/internal/adapters/manualpayout"
	"dashuri/backend/internal/adapters/postgres"
	"dashuri/backend/internal/modules/economy"
	"dashuri/backend/internal/modules/ledger"
	"dashuri/backend/internal/modules/payouts"
	"dashuri/backend/internal/platform/auth"
	"dashuri/backend/internal/platform/clock"
	"dashuri/backend/internal/platform/db"
	"dashuri/backend/internal/testsupport/pgtest"
)

// newManualPayoutEnv is a payout environment with PAYOUT_PROVIDER=manual.
func newManualPayoutEnv(t *testing.T) *payoutEnv {
	t.Helper()
	api, adm := pgtest.Pools(t)
	e := &payoutEnv{api: api, adm: adm}
	e.svc = payouts.NewService(payouts.Deps{Rules: economy.Founder(), Repo: postgres.PayoutsRepo{Pool: api, Tx: db.TxManager{Pool: api}},
		Provider: manualpayout.Provider{}, Enabled: true, Clock: clock.System{}})
	e.fin = principal(pgtest.NewUser(t, adm, true, "finance"), auth.RoleFinance)
	return e
}

func (e *payoutEnv) verifiedUPI(t *testing.T, host auth.Principal, vpa string) {
	t.Helper()
	ctx := context.Background()
	m, err := e.svc.SetPayoutMethod(ctx, host, payouts.PayoutMethodRequest{Method: "vpa", HolderName: "Asha Kumari", VPA: vpa})
	if err != nil || m.ValidationStatus != "completed" || m.Verified {
		t.Fatalf("%+v %v", m, err)
	}
	if _, err := e.svc.ReviewBeneficiary(ctx, e.fin, host.UserID, payouts.BeneficiaryReviewRequest{Decision: "approve", Note: "UPI app shows Asha Kumari"}); err != nil {
		t.Fatal(err)
	}
}

func TestManualPayoutPaidWithUTR(t *testing.T) {
	e := newManualPayoutEnv(t)
	ctx := context.Background()
	host := e.approvedHost(t, 250000)

	// Bank accounts are refused in manual mode: UPI ids only.
	if _, err := e.svc.SetPayoutMethod(ctx, host, payouts.PayoutMethodRequest{Method: "bank_account", HolderName: "Asha Kumari",
		AccountNumber: "123456789012", IFSC: "HDFC0001234"}); ruleCode(err) != "upi_only" {
		t.Fatalf("bank account accepted: %v", err)
	}
	e.verifiedUPI(t, host, "Asha.K@okaxis")

	w, err := e.svc.RequestWithdrawal(ctx, host, payouts.WithdrawalRequest{Beans: 200000})
	if err != nil {
		t.Fatal(err)
	}
	// Marking paid before approval is refused.
	if _, err := e.svc.MarkPaid(ctx, e.fin, w.Id, payouts.ManualSettlementRequest{UTR: "412345678901"}); ruleCode(err) != "withdrawal_state" {
		t.Fatalf("mark paid before approval: %v", err)
	}
	d, err := e.svc.ApproveWithdrawal(ctx, e.fin, w.Id, payouts.ReviewRequest{Note: "weekly batch"})
	if err != nil || d.Withdrawal.Status != "processing" || len(d.Attempts) != 1 {
		t.Fatalf("%+v %v", d, err)
	}
	a := d.Attempts[0]
	if a.Status != "queued" || a.Mode != "UPI" || a.Provider != "manual" || a.PayTo == nil || *a.PayTo != "asha.k@okaxis" || a.AmountPaise != w.AmountPaise {
		t.Fatalf("attempt %+v pay_to=%v", a, a.PayTo)
	}
	// Still queued after a sync: only finance moves a manual payout.
	if d, err = e.svc.SyncWithdrawal(ctx, e.fin, w.Id); err != nil || d.Attempts[0].Status != "queued" {
		t.Fatalf("sync: %+v %v", d.Attempts, err)
	}
	// The host cannot mark their own withdrawal paid.
	if _, err := e.svc.MarkPaid(ctx, principal(host.UserID, auth.RoleFinance), w.Id, payouts.ManualSettlementRequest{UTR: "412345678901"}); ruleCode(err) != "own_withdrawal" {
		t.Fatalf("self mark paid: %v", err)
	}
	d, err = e.svc.MarkPaid(ctx, e.fin, w.Id, payouts.ManualSettlementRequest{UTR: "412345678901", Note: "paid from SBI by UPI"})
	if err != nil || d.Withdrawal.Status != "paid" || d.Attempts[0].Status != "processed" || d.Attempts[0].UTR == nil || *d.Attempts[0].UTR != "412345678901" {
		t.Fatalf("%+v %v", d, err)
	}
	if p := balance(t, e.api, host.UserID, ledger.UserBeanPayoutPending); p != 0 {
		t.Fatalf("pending %d", p)
	}
	if n := count(t, e.adm, `select count(*) from ledger.journal_entries where entry_type = 'payout_paid' and reference = $1`, w.Id); n != 1 {
		t.Fatalf("paid entries %d", n)
	}
	// Marking paid twice does nothing (and posts nothing).
	if _, err := e.svc.MarkPaid(ctx, e.fin, w.Id, payouts.ManualSettlementRequest{UTR: "412345678901"}); ruleCode(err) != "withdrawal_state" {
		t.Fatalf("double mark paid: %v", err)
	}
	if n := count(t, e.adm, `select count(*) from ledger.journal_entries where entry_type = 'payout_paid' and reference = $1`, w.Id); n != 1 {
		t.Fatalf("paid entries after replay %d", n)
	}
	if n := count(t, e.adm, `select count(*) from audit.events where action = 'payouts.manual_marked_paid' and target = $1`, w.Id); n != 1 {
		t.Fatalf("audit events %d", n)
	}
}

func TestManualPayoutFailedThenReleased(t *testing.T) {
	e := newManualPayoutEnv(t)
	ctx := context.Background()
	host := e.approvedHost(t, 100000)
	e.verifiedUPI(t, host, "asha@oksbi")
	w, err := e.svc.RequestWithdrawal(ctx, host, payouts.WithdrawalRequest{Beans: 100000})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ApproveWithdrawal(ctx, e.fin, w.Id, payouts.ReviewRequest{}); err != nil {
		t.Fatal(err)
	}
	d, err := e.svc.MarkFailed(ctx, e.fin, w.Id, payouts.ManualSettlementRequest{Reason: "UPI id not found"})
	if err != nil || d.Withdrawal.Status != "attention" || d.Attempts[0].Status != "failed" {
		t.Fatalf("%+v %v", d, err)
	}
	// Retry makes a new manual attempt for the same UPI id.
	d, err = e.svc.RetryWithdrawal(ctx, e.fin, w.Id, payouts.ReviewRequest{Note: "host fixed the UPI app"})
	if err != nil || len(d.Attempts) != 2 || d.Attempts[1].Status != "queued" {
		t.Fatalf("retry: %+v %v", d, err)
	}
	if _, err := e.svc.MarkFailed(ctx, e.fin, w.Id, payouts.ManualSettlementRequest{Reason: "bank declined"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ReleaseWithdrawal(ctx, e.fin, w.Id, payouts.ReviewRequest{Note: "giving the Beans back"}); err != nil {
		t.Fatal(err)
	}
	if a, p := balance(t, e.api, host.UserID, ledger.UserBeanAvailable), balance(t, e.api, host.UserID, ledger.UserBeanPayoutPending); a != 100000 || p != 0 {
		t.Fatalf("available=%d pending=%d", a, p)
	}
}

func TestManualPayoutDestinationNotShared(t *testing.T) {
	e := newManualPayoutEnv(t)
	ctx := context.Background()
	a := e.approvedHost(t, 1000)
	b := e.approvedHost(t, 1000)
	if _, err := e.svc.SetPayoutMethod(ctx, a, payouts.PayoutMethodRequest{Method: "vpa", HolderName: "A", VPA: "same@okicici"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SetPayoutMethod(ctx, b, payouts.PayoutMethodRequest{Method: "vpa", HolderName: "B", VPA: "Same@okicici"}); ruleCode(err) != "payout_method_in_use" {
		t.Fatalf("shared UPI id accepted: %v", err)
	}
}

func TestMarkPaidRefusedForProviderPayouts(t *testing.T) {
	e := newPayoutEnv(t) // RazorpayX
	if _, err := e.svc.MarkPaid(context.Background(), e.fin, pgtest.UUID(), payouts.ManualSettlementRequest{UTR: "412345678901"}); ruleCode(err) != "not_manual_payouts" {
		t.Fatalf("mark paid with RazorpayX: %v", err)
	}
}
