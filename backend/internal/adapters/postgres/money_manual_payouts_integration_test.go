//go:build integration

package postgres_test

import (
	"bytes"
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
	// 5% processing fee comes out of the amount: ₹1,000 gross, ₹50 fee, ₹950 net.
	if w.AmountPaise != 100000 || w.FeePaise != 5000 || w.NetPaise != 95000 {
		t.Fatalf("fee: gross %d fee %d net %d", w.AmountPaise, w.FeePaise, w.NetPaise)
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
	if a.Status != "queued" || a.Mode != "UPI" || a.Provider != "manual" || a.PayTo == nil || *a.PayTo != "asha.k@okaxis" || a.AmountPaise != w.NetPaise {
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
	// The ledger matches the bank: ₹950 (1,90,000 Beans) paid out, ₹50
	// (10,000 Beans) kept as the processing fee.
	legs := map[string]int64{}
	rows, err := e.adm.Query(ctx, `select a.kind, p.amount from ledger.postings p join ledger.accounts a on a.id = p.account_id
		join ledger.journal_entries j on j.id = p.entry_id where j.entry_type = 'payout_paid' and j.reference = $1`, w.Id)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var k string
		var amt int64
		if err := rows.Scan(&k, &amt); err != nil {
			t.Fatal(err)
		}
		legs[k] += amt
	}
	rows.Close()
	if legs["bean_payout_pending"] != -200000 || legs["sys_bean_paid_out"] != 190000 || legs["sys_bean_payout_fee"] != 10000 {
		t.Fatalf("payout legs %v", legs)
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
	// The same UTR cannot mark a second withdrawal paid (copy-paste guard).
	other := e.approvedHost(t, 100000)
	e.verifiedUPI(t, other, "ravi@oksbi")
	w2, err := e.svc.RequestWithdrawal(ctx, other, payouts.WithdrawalRequest{Beans: 100000})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.ApproveWithdrawal(ctx, e.fin, w2.Id, payouts.ReviewRequest{}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.MarkPaid(ctx, e.fin, w2.Id, payouts.ManualSettlementRequest{UTR: "412345678901"}); ruleCode(err) != "utr_already_used" {
		t.Fatalf("reused UTR: %v", err)
	}
	if d, err := e.svc.MarkPaid(ctx, e.fin, w2.Id, payouts.ManualSettlementRequest{UTR: "412345678902"}); err != nil || d.Withdrawal.Status != "paid" {
		t.Fatalf("%+v %v", d, err)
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

// Founder decision 7 Dec 2026: payouts need a Verified Host and a bank account
// with IFSC or a UPI id. No identity document.
func TestManualPayoutToBankWithoutIdentityCheck(t *testing.T) {
	e := newManualPayoutEnv(t)
	ctx := context.Background()
	provider, err := manualpayout.New(bytes.Repeat([]byte{3}, 32))
	if err != nil {
		t.Fatal(err)
	}
	e.svc = payouts.NewService(payouts.Deps{Rules: economy.Founder(), Repo: postgres.PayoutsRepo{Pool: e.api, Tx: db.TxManager{Pool: e.api}},
		Provider: provider, Enabled: true, Clock: clock.System{}})
	host := e.approvedHost(t, 100000)
	if _, err := e.adm.Exec(ctx, `update hosting.hosts set kyc_state = 'not_started' where user_id = $1`, host.UserID); err != nil {
		t.Fatal(err)
	}
	in := payouts.PayoutMethodRequest{Method: "bank_account", HolderName: "Asha Kumari", AccountNumber: "123456789012", IFSC: "HDFC0001234"}
	m, err := e.svc.SetPayoutMethod(ctx, host, in)
	if err != nil || m.AccountLast4 == nil || *m.AccountLast4 != "9012" {
		t.Fatalf("%+v %v", m, err)
	}
	if n := count(t, e.adm, `select count(*) from payouts.beneficiaries where fund_account_id like '%123456789012%' or beneficiary_ref like '%123456789012%'`); n != 0 {
		t.Fatal("account number stored in the clear")
	}
	if _, err := e.svc.SetPayoutMethod(ctx, e.approvedHost(t, 1000), in); ruleCode(err) != "payout_method_in_use" {
		t.Fatalf("shared account: %v", err)
	}
	if _, err := e.svc.ReviewBeneficiary(ctx, e.fin, host.UserID, payouts.BeneficiaryReviewRequest{Decision: "approve", Note: "name checked"}); err != nil {
		t.Fatal(err)
	}
	w, err := e.svc.RequestWithdrawal(ctx, host, payouts.WithdrawalRequest{Beans: 100000})
	if err != nil {
		t.Fatal(err)
	}
	d, err := e.svc.ApproveWithdrawal(ctx, e.fin, w.Id, payouts.ReviewRequest{})
	if err != nil || len(d.Attempts) != 1 {
		t.Fatalf("%+v %v", d, err)
	}
	a := d.Attempts[0]
	if a.Mode != "IMPS" || a.PayTo == nil || *a.PayTo != "123456789012" || a.PayToIFSC == nil || *a.PayToIFSC != "HDFC0001234" {
		t.Fatalf("attempt %+v %v %v", a, a.PayTo, a.PayToIFSC)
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
