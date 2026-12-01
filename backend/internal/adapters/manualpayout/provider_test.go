package manualpayout

import (
	"context"
	"errors"
	"testing"

	"dashuri/backend/internal/modules/payouts"
)

func TestFundAccountUPIOnly(t *testing.T) {
	p := Provider{}
	ctx := context.Background()
	id, err := p.CreateFundAccount(ctx, "c", payouts.PayoutMethodInput{Method: "vpa", VPA: "  Asha.K@OkAxis "})
	if err != nil || id != "upi:asha.k@okaxis" || PayTo(id) != "asha.k@okaxis" {
		t.Fatalf("%q %v", id, err)
	}
	for _, in := range []payouts.PayoutMethodInput{
		{Method: "bank_account", AccountNumber: "123456789012", IFSC: "HDFC0001234"},
		{Method: "vpa", VPA: "no-at-sign"},
		{Method: "vpa", VPA: "a@1bank"},
		{Method: "vpa", VPA: ""},
	} {
		if _, err := p.CreateFundAccount(ctx, "c", in); !errors.Is(err, payouts.ErrProviderRejected) {
			t.Errorf("%+v accepted: %v", in, err)
		}
	}
	if PayTo("fa_123") != "" {
		t.Error("non-manual fund account has a pay-to")
	}
}

func TestPayoutStaysQueuedAndIsIdempotent(t *testing.T) {
	p := Provider{}
	ctx := context.Background()
	in := payouts.PayoutRequest{ReferenceID: "att-1", FundAccountID: "upi:a@oksbi", AmountPaise: 5000}
	a, err := p.CreatePayout(ctx, in)
	b, _ := p.CreatePayout(ctx, in)
	if err != nil || a.ID != b.ID || a.Status != payouts.PayoutQueued || a.AmountPaise != 5000 {
		t.Fatalf("%+v %+v %v", a, b, err)
	}
	if got, _ := p.Payout(ctx, a.ID); got.Status != payouts.PayoutQueued || got.ReferenceID != "att-1" {
		t.Fatalf("%+v", got)
	}
	if found, _ := p.PayoutsByReference(ctx, "att-1"); len(found) != 1 || found[0].ID != a.ID {
		t.Fatalf("%+v", found)
	}
	if _, err := p.CreatePayout(ctx, payouts.PayoutRequest{ReferenceID: "x", FundAccountID: "fa_123"}); !errors.Is(err, payouts.ErrProviderRejected) {
		t.Fatalf("non-UPI destination: %v", err)
	}
	if v, _ := p.ValidateFundAccount(ctx, "upi:a@oksbi", "host"); v.Status != payouts.ValidationCompleted || v.AccountStatus != "active" {
		t.Fatalf("%+v", v)
	}
	if p.VerifyWebhook([]byte("{}"), "sig") {
		t.Fatal("webhook accepted")
	}
}
