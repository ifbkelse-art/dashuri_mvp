package razorpay

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"dashuri/backend/internal/modules/payouts"
	"dashuri/backend/internal/modules/purchases"
)

// Known-answer vector: HMAC-SHA256("order_X|pay_Y", "secret"), computed
// independently (openssl dgst -sha256 -hmac secret).
func TestCheckoutSignatureKnownAnswer(t *testing.T) {
	g := NewGateway("rzp_test_k", "secret", "whsec", nil)
	sig := HMACHex("secret", []byte("order_X|pay_Y"))
	if sig != "bff0253d929e5412fff37172ea2b01ce8c27545979cf78d688763d7eb9307cef" {
		t.Fatalf("HMAC does not match the openssl vector: %s", sig)
	}
	if !g.VerifyCheckoutSignature("order_X", "pay_Y", sig) {
		t.Fatal("valid signature refused")
	}
	if !g.VerifyCheckoutSignature("order_X", "pay_Y", strings.ToUpper(sig)) {
		t.Fatal("hex case must not matter")
	}
	for _, c := range []struct{ o, p, s string }{
		{"order_X", "pay_Z", sig}, // payment id swapped
		{"order_Z", "pay_Y", sig}, // order id swapped
		{"order_X", "pay_Y", ""},  // missing
		{"", "", HMACHex("secret", []byte("|"))},
	} {
		if g.VerifyCheckoutSignature(c.o, c.p, c.s) {
			t.Fatalf("accepted %+v", c)
		}
	}
	// The webhook secret is NOT the key secret.
	if g.VerifyWebhook([]byte(`{}`), HMACHex("secret", []byte(`{}`))) {
		t.Fatal("webhook verified with the key secret")
	}
	if !g.VerifyWebhook([]byte(`{}`), HMACHex("whsec", []byte(`{}`))) {
		t.Fatal("webhook with the webhook secret refused")
	}
	if NewGateway("k", "s", "", nil).VerifyWebhook([]byte(`{}`), HMACHex("", []byte(`{}`))) {
		t.Fatal("empty webhook secret must never verify")
	}
}

func TestModeFromKey(t *testing.T) {
	if ModeOf("rzp_live_abc") != "live" || ModeOf("rzp_test_abc") != "test" || ModeOf("") != "test" {
		t.Fatal("mode")
	}
}

func server(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s
}

func TestGatewayRequestsAndErrorMapping(t *testing.T) {
	var gotAuth, gotBody string
	srv := server(t, func(w http.ResponseWriter, r *http.Request) {
		u, p, _ := r.BasicAuth()
		gotAuth = u + ":" + p
		b := make([]byte, r.ContentLength)
		_, _ = r.Body.Read(b)
		gotBody = string(b)
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/orders":
			_, _ = w.Write([]byte(`{"id":"order_1","amount":9900,"currency":"INR","receipt":"dsh_x","status":"created","notes":[]}`))
		case r.URL.Path == "/v1/payments/pay_missing":
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":{"code":"BAD_REQUEST_ERROR","description":"The id provided does not exist"}}`))
		case r.URL.Path == "/v1/payments/pay_bad/capture":
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":{"code":"BAD_REQUEST_ERROR","description":"Capture amount must be equal to the amount authorized"}}`))
		case r.URL.Path == "/v1/payments/pay_5xx":
			w.WriteHeader(502)
		case r.URL.Path == "/v1/payments/pay_1":
			_, _ = w.Write([]byte(`{"id":"pay_1","order_id":"order_1","status":"captured","method":"upi","amount":9900,"currency":"INR",
				"fee":234,"tax":36,"amount_refunded":0,"captured":true,"created_at":1764500000,"notes":{"dashuri_order_id":"dsh_x"}}`))
		default:
			w.WriteHeader(404)
		}
	})
	g := NewGateway("rzp_test_k", "sekret", "wh", srv.Client())
	g.BaseURL = srv.URL
	ctx := context.Background()

	o, err := g.CreateOrder(ctx, purchases.GatewayCreateOrder{Receipt: "dsh_x", AmountPaise: 9900, Currency: "INR", Notes: map[string]string{"a": "b"}})
	if err != nil || o.ID != "order_1" || o.AmountPaise != 9900 || o.Receipt != "dsh_x" {
		t.Fatalf("%+v %v", o, err)
	}
	if gotAuth != "rzp_test_k:sekret" {
		t.Fatalf("basic auth %q", gotAuth)
	}
	var body map[string]any
	_ = json.Unmarshal([]byte(gotBody), &body)
	if body["amount"] != float64(9900) || body["currency"] != "INR" || body["receipt"] != "dsh_x" {
		t.Fatalf("body %s", gotBody)
	}

	p, err := g.Payment(ctx, "pay_1")
	if err != nil || p.Status != "captured" || p.OrderID != "order_1" || *p.FeePaise != 234 || *p.TaxPaise != 36 || p.Notes["dashuri_order_id"] != "dsh_x" {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := g.Payment(ctx, "pay_missing"); !errors.Is(err, purchases.ErrGatewayNotFound) {
		t.Fatalf("want not found, got %v", err)
	}
	if _, err := g.Capture(ctx, "pay_bad", 1, "INR"); !errors.Is(err, purchases.ErrGatewayRejected) {
		t.Fatalf("want rejected, got %v", err)
	}
	_, err = g.Payment(ctx, "pay_5xx")
	if err == nil || errors.Is(err, purchases.ErrGatewayRejected) || errors.Is(err, purchases.ErrGatewayNotFound) {
		t.Fatalf("5xx must be transient, got %v", err)
	}
	if strings.Contains(err.Error(), "sekret") {
		t.Fatal("secret leaked into an error")
	}
}

func TestPayoutSendsIdempotencyHeaderAndMapsStatus(t *testing.T) {
	var key, gotBody string
	srv := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/payouts" && r.Method == http.MethodPost {
			key = r.Header.Get("X-Payout-Idempotency")
			b := make([]byte, r.ContentLength)
			_, _ = r.Body.Read(b)
			gotBody = string(b)
			_, _ = w.Write([]byte(`{"id":"pout_1","fund_account_id":"fa_1","amount":50000,"fees":590,"tax":90,"status":"processing",
				"utr":null,"reference_id":"att_1","status_details":null,"created_at":1764500000}`))
			return
		}
		w.WriteHeader(404)
	})
	p := NewPayouts("rzp_test_x", "s", "2323230000000000", "wh", srv.Client())
	p.BaseURL = srv.URL
	out, err := p.CreatePayout(context.Background(), payouts.PayoutRequest{IdempotencyKey: "dsh-att_1", ReferenceID: "att_1",
		FundAccountID: "fa_1", AmountPaise: 50000, Mode: "IMPS", Narration: "Dashuri host payout! #1 and a long tail beyond thirty"})
	if err != nil || out.ID != "pout_1" || out.Status != payouts.PayoutProcessing || *out.FeesPaise != 590 || out.ReferenceID != "att_1" {
		t.Fatalf("%+v %v", out, err)
	}
	if key != "dsh-att_1" {
		t.Fatalf("idempotency header %q", key)
	}
	var body map[string]any
	_ = json.Unmarshal([]byte(gotBody), &body)
	if body["account_number"] != "2323230000000000" || body["purpose"] != "payout" || body["queue_if_low_balance"] != true ||
		len(body["narration"].(string)) > 30 || strings.ContainsAny(body["narration"].(string), "!#") {
		t.Fatalf("body %s", gotBody)
	}
	if _, err := p.CreatePayout(context.Background(), payouts.PayoutRequest{}); !errors.Is(err, payouts.ErrProviderRejected) {
		t.Fatal("a payout without an idempotency key must be refused locally")
	}
}

func TestNotesTolerateEmptyArray(t *testing.T) {
	if len(notes(json.RawMessage(`[]`))) != 0 || notes(json.RawMessage(`{"a":"b","n":5}`))["n"] != "5" {
		t.Fatal("notes")
	}
	_ = time.Now
}
