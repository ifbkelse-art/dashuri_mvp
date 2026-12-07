package manualpayout

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"dashuri/backend/internal/modules/payouts"
)

func TestFundAccountUPIOnly(t *testing.T) {
	p := Provider{}
	ctx := context.Background()
	id, err := p.CreateFundAccount(ctx, "c", payouts.PayoutMethodInput{Method: "vpa", VPA: "  Asha.K@OkAxis "})
	if err != nil || id != "upi:asha.k@okaxis" {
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
	if to, ifsc, ok := p.Destination(id); !ok || to != "asha.k@okaxis" || ifsc != "" {
		t.Errorf("destination %q %q %v", to, ifsc, ok)
	}
	if _, _, ok := p.Destination("fa_123"); ok {
		t.Error("non-manual fund account has a pay-to")
	}
}

func TestBankAccountsAreEncrypted(t *testing.T) {
	ctx := context.Background()
	p, err := New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	in := payouts.PayoutMethodInput{Method: "bank_account", AccountNumber: "123456789012", IFSC: "HDFC0001234"}
	id, err := p.CreateFundAccount(ctx, "c", in)
	if err != nil || strings.Contains(id, "123456789012") || strings.Contains(id, "HDFC") {
		t.Fatalf("stored in the clear: %q %v", id, err)
	}
	// The same account gives the same id, so two hosts cannot share it.
	if again, _ := p.CreateFundAccount(ctx, "other", in); again != id {
		t.Fatalf("%q != %q", again, id)
	}
	if to, ifsc, ok := p.Destination(id); !ok || to != "123456789012" || ifsc != "HDFC0001234" {
		t.Fatalf("%q %q %v", to, ifsc, ok)
	}
	if _, err := p.CreatePayout(ctx, payouts.PayoutRequest{ReferenceID: "a", FundAccountID: id}); err != nil {
		t.Fatal(err)
	}
	other, _ := New(bytes.Repeat([]byte{8}, 32))
	if _, _, ok := other.Destination(id); ok {
		t.Fatal("read with the wrong key")
	}
	if _, err := New([]byte("short")); err == nil {
		t.Fatal("short key accepted")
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
