//go:build integration

package postgres_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"dashuri/backend/internal/adapters/razorpay"
)

const (
	rzpKey      = "rzp_test_fake"
	rzpSecret   = "rzp-secret"
	rzpWebhook  = "rzp-webhook-secret"
	rzpxKey     = "rzp_test_xfake"
	rzpxSecret  = "rzpx-secret"
	rzpxWebhook = "rzpx-webhook-secret"
	rzpxAccount = "2323230000000000"
)

// fakeRazorpay is an httptest stand-in for the Razorpay Payments and
// RazorpayX APIs: same paths, Basic auth, amounts in paise, the same error
// envelope, and idempotent Create Payout keyed by X-Payout-Idempotency.
type fakeRazorpay struct {
	mu  sync.Mutex
	srv *httptest.Server
	seq int
	run string // unique per fake, so ids never collide across tests sharing a database

	orders   map[string]map[string]any
	payments map[string]map[string]any
	refunds  map[string]map[string]any
	disputes map[string]map[string]any

	contacts     map[string]bool
	fundAccounts map[string]map[string]any
	validations  map[string]map[string]any
	payouts      map[string]map[string]any
	idem         map[string]string // idempotency key → payout id

	captures, payoutCreates int
	// dropPayoutResponses makes the next N Create Payout calls create the
	// payout but answer 503 (a lost response).
	dropPayoutResponses int
	// validationResult is applied to new validations (status, account_status, registered_name).
	validationResult map[string]any
}

func newFakeRazorpay(t *testing.T) *fakeRazorpay {
	f := &fakeRazorpay{orders: map[string]map[string]any{}, payments: map[string]map[string]any{}, refunds: map[string]map[string]any{},
		disputes: map[string]map[string]any{}, contacts: map[string]bool{}, fundAccounts: map[string]map[string]any{},
		validations: map[string]map[string]any{}, payouts: map[string]map[string]any{}, idem: map[string]string{},
		validationResult: map[string]any{"status": "completed", "account_status": "active", "registered_name": "ASHA KUMARI"},
		run:              fmt.Sprintf("%x", time.Now().UnixNano())}
	mux := http.NewServeMux()
	auth := func(h http.HandlerFunc, key, secret string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			u, p, ok := r.BasicAuth()
			if !ok || u != key || p != secret {
				w.WriteHeader(401)
				_, _ = w.Write([]byte(`{"error":{"code":"BAD_REQUEST_ERROR","description":"Authentication failed"}}`))
				return
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			h(w, r)
		}
	}
	pay := func(h http.HandlerFunc) http.HandlerFunc { return auth(h, rzpKey, rzpSecret) }
	x := func(h http.HandlerFunc) http.HandlerFunc { return auth(h, rzpxKey, rzpxSecret) }
	notFound := func(w http.ResponseWriter) {
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"error":{"code":"BAD_REQUEST_ERROR","description":"The id provided does not exist"}}`))
	}
	write := func(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) }
	list := func(w http.ResponseWriter, items []map[string]any) {
		if items == nil {
			items = []map[string]any{}
		}
		write(w, map[string]any{"entity": "collection", "count": len(items), "items": items})
	}
	body := func(r *http.Request) map[string]any {
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		return m
	}

	mux.HandleFunc("POST /v1/orders", pay(func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		id := f.id("order")
		o := map[string]any{"id": id, "entity": "order", "amount": b["amount"], "currency": b["currency"], "receipt": b["receipt"],
			"status": "created", "notes": b["notes"]}
		f.orders[id] = o
		write(w, o)
	}))
	mux.HandleFunc("GET /v1/orders/{id}/payments", pay(func(w http.ResponseWriter, r *http.Request) {
		var out []map[string]any
		for _, p := range f.payments {
			if p["order_id"] == r.PathValue("id") {
				out = append(out, p)
			}
		}
		list(w, out)
	}))
	mux.HandleFunc("GET /v1/payments", pay(func(w http.ResponseWriter, r *http.Request) {
		var out []map[string]any
		for _, p := range f.payments {
			out = append(out, p)
		}
		list(w, out)
	}))
	mux.HandleFunc("GET /v1/payments/{id}", pay(func(w http.ResponseWriter, r *http.Request) {
		p, ok := f.payments[r.PathValue("id")]
		if !ok {
			notFound(w)
			return
		}
		write(w, p)
	}))
	mux.HandleFunc("POST /v1/payments/{id}/capture", pay(func(w http.ResponseWriter, r *http.Request) {
		p, ok := f.payments[r.PathValue("id")]
		if !ok {
			notFound(w)
			return
		}
		b := body(r)
		if p["status"] != "authorized" || toI(b["amount"]) != toI(p["amount"]) {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":{"code":"BAD_REQUEST_ERROR","description":"This payment has already been captured or amount differs"}}`))
			return
		}
		f.captures++
		p["status"], p["captured"], p["fee"], p["tax"] = "captured", true, 236, 36
		write(w, p)
	}))
	mux.HandleFunc("POST /v1/payments/{id}/refund", pay(func(w http.ResponseWriter, r *http.Request) {
		p, ok := f.payments[r.PathValue("id")]
		if !ok {
			notFound(w)
			return
		}
		b := body(r)
		amt := int64(b["amount"].(float64))
		if p["status"] != "captured" && p["status"] != "refunded" || amt+toI(p["amount_refunded"]) > toI(p["amount"]) {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":{"code":"BAD_REQUEST_ERROR","description":"The refund amount exceeds the amount captured"}}`))
			return
		}
		id := f.id("rfnd")
		rf := map[string]any{"id": id, "payment_id": p["id"], "amount": amt, "status": "processed", "notes": b["notes"], "created_at": time.Now().Unix()}
		f.refunds[id] = rf
		p["amount_refunded"] = toI(p["amount_refunded"]) + amt
		if toI(p["amount_refunded"]) == toI(p["amount"]) {
			p["status"] = "refunded"
		}
		write(w, rf)
	}))
	mux.HandleFunc("GET /v1/payments/{id}/refunds", pay(func(w http.ResponseWriter, r *http.Request) {
		var out []map[string]any
		for _, rf := range f.refunds {
			if rf["payment_id"] == r.PathValue("id") {
				out = append(out, rf)
			}
		}
		list(w, out)
	}))
	mux.HandleFunc("GET /v1/disputes/{id}", pay(func(w http.ResponseWriter, r *http.Request) {
		d, ok := f.disputes[r.PathValue("id")]
		if !ok {
			notFound(w)
			return
		}
		write(w, d)
	}))

	// RazorpayX
	mux.HandleFunc("POST /v1/contacts", x(func(w http.ResponseWriter, r *http.Request) {
		id := f.id("cont")
		f.contacts[id] = true
		write(w, map[string]any{"id": id})
	}))
	mux.HandleFunc("POST /v1/fund_accounts", x(func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		if !f.contacts[fmt.Sprint(b["contact_id"])] {
			notFound(w)
			return
		}
		id := f.id("fa")
		f.fundAccounts[id] = b
		write(w, map[string]any{"id": id})
	}))
	mux.HandleFunc("POST /v1/fund_accounts/validations", x(func(w http.ResponseWriter, r *http.Request) {
		b := body(r)
		if b["account_number"] != rzpxAccount {
			w.WriteHeader(400)
			return
		}
		id := f.id("fav")
		v := map[string]any{"id": id, "status": f.validationResult["status"], "results": map[string]any{
			"account_status": f.validationResult["account_status"], "registered_name": f.validationResult["registered_name"]}}
		f.validations[id] = v
		write(w, v)
	}))
	mux.HandleFunc("GET /v1/fund_accounts/validations/{id}", x(func(w http.ResponseWriter, r *http.Request) {
		v, ok := f.validations[r.PathValue("id")]
		if !ok {
			notFound(w)
			return
		}
		write(w, v)
	}))
	mux.HandleFunc("POST /v1/payouts", x(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("X-Payout-Idempotency")
		if key == "" {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":{"code":"BAD_REQUEST_ERROR","description":"X-Payout-Idempotency header is mandatory"}}`))
			return
		}
		if id, ok := f.idem[key]; ok {
			write(w, f.payouts[id])
			return
		}
		b := body(r)
		if _, ok := f.fundAccounts[fmt.Sprint(b["fund_account_id"])]; !ok || b["account_number"] != rzpxAccount {
			notFound(w)
			return
		}
		f.payoutCreates++
		id := f.id("pout")
		p := map[string]any{"id": id, "fund_account_id": b["fund_account_id"], "amount": b["amount"], "status": "processing",
			"reference_id": b["reference_id"], "mode": b["mode"], "fees": 590, "tax": 90, "utr": nil, "created_at": time.Now().Unix()}
		f.payouts[id], f.idem[key] = p, id
		if f.dropPayoutResponses > 0 {
			f.dropPayoutResponses--
			w.WriteHeader(503)
			return
		}
		write(w, p)
	}))
	mux.HandleFunc("GET /v1/payouts/{id}", x(func(w http.ResponseWriter, r *http.Request) {
		p, ok := f.payouts[r.PathValue("id")]
		if !ok {
			notFound(w)
			return
		}
		write(w, p)
	}))
	mux.HandleFunc("GET /v1/payouts", x(func(w http.ResponseWriter, r *http.Request) {
		var out []map[string]any
		for _, p := range f.payouts {
			if p["reference_id"] == r.URL.Query().Get("reference_id") {
				out = append(out, p)
			}
		}
		list(w, out)
	}))
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func toI(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	}
	return 0
}

func (f *fakeRazorpay) id(prefix string) string {
	f.seq++
	return fmt.Sprintf("%s_%s%04d", prefix, f.run, f.seq)
}

func (f *fakeRazorpay) gateway() *razorpay.Gateway {
	g := razorpay.NewGateway(rzpKey, rzpSecret, rzpWebhook, f.srv.Client())
	g.BaseURL = f.srv.URL
	return g
}

func (f *fakeRazorpay) payoutsClient() *razorpay.Payouts {
	p := razorpay.NewPayouts(rzpxKey, rzpxSecret, rzpxAccount, rzpxWebhook, f.srv.Client())
	p.BaseURL = f.srv.URL
	return p
}

// pay records a payment attempt on a provider order and returns its id.
// status: authorized | captured | failed. amount 0 uses the order amount.
func (f *fakeRazorpay) pay(providerOrderID, status string, amount int64) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	o := f.orders[providerOrderID]
	if amount == 0 {
		amount = toI(o["amount"])
	}
	id := f.id("pay")
	p := map[string]any{"id": id, "entity": "payment", "order_id": providerOrderID, "status": status, "method": "upi",
		"amount": amount, "currency": "INR", "amount_refunded": 0, "captured": status == "captured", "created_at": time.Now().Unix(),
		"fee": nil, "tax": nil, "notes": []any{}}
	if status == "captured" {
		p["fee"], p["tax"] = 236, 36
		o["status"] = "paid"
	}
	if status == "failed" {
		p["error_code"], p["error_reason"] = "BAD_REQUEST_ERROR", "payment_failed"
	}
	f.payments[id] = p
	return id
}

func (f *fakeRazorpay) set(table map[string]map[string]any, id string, kv map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, v := range kv {
		table[id][k] = v
	}
}

// providerRefund simulates a refund made from the Razorpay dashboard.
func (f *fakeRazorpay) providerRefund(paymentID string, amount int64) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := f.payments[paymentID]
	id := f.id("rfnd")
	f.refunds[id] = map[string]any{"id": id, "payment_id": paymentID, "amount": amount, "status": "processed", "notes": []any{}, "created_at": time.Now().Unix()}
	p["amount_refunded"] = toI(p["amount_refunded"]) + amount
	if toI(p["amount_refunded"]) == toI(p["amount"]) {
		p["status"] = "refunded"
	}
	return id
}

func (f *fakeRazorpay) dispute(paymentID, status string, amount int64) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := f.id("disp")
	f.disputes[id] = map[string]any{"id": id, "payment_id": paymentID, "amount": amount, "status": status, "phase": "chargeback",
		"reason_code": "fraud", "respond_by": time.Now().Add(72 * time.Hour).Unix()}
	return id
}

// signed builds a webhook delivery signed with secret.
func signed(secret, eventID string, v any) ([]byte, map[string]string) {
	b, _ := json.Marshal(v)
	return b, map[string]string{"X-Razorpay-Signature": razorpay.HMACHex(secret, b), "X-Razorpay-Event-Id": eventID}
}

func paymentEvent(event, paymentID, orderID string) map[string]any {
	return map[string]any{"entity": "event", "event": event, "account_id": "acc_T", "created_at": time.Now().Unix(),
		"payload": map[string]any{"payment": map[string]any{"entity": map[string]any{"id": paymentID, "order_id": orderID, "amount": 1}}}}
}

func entityEvent(event, key, id string, extra map[string]any) map[string]any {
	e := map[string]any{"id": id}
	for k, v := range extra {
		e[k] = v
	}
	return map[string]any{"entity": "event", "event": event, "payload": map[string]any{key: map[string]any{"entity": e}}}
}

func eventID() string { return "evt_" + strings.ReplaceAll(fmt.Sprint(time.Now().UnixNano()), "-", "") }
