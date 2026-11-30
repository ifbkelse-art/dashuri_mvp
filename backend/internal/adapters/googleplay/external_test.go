package googleplay

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"dashuri/backend/internal/modules/purchases"
)

func TestExternalTransactionsRequestsAndErrorMapping(t *testing.T) {
	var gotPath, gotQuery string
	var gotBody map[string]any
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_, _ = w.Write([]byte(`{"access_token":"at","expires_in":3600}`))
			return
		}
		gotPath, gotQuery = r.URL.Path, r.URL.Query().Get("externalTransactionId")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(status)
		switch status {
		case http.StatusOK:
			_, _ = w.Write([]byte(`{"transactionState":"TRANSACTION_REPORTED","testPurchase":{}}`))
		case http.StatusConflict:
			_, _ = w.Write([]byte(`{"error":{"code":409,"message":"exists","status":"ALREADY_EXISTS"}}`))
		default:
			_, _ = w.Write([]byte(`{"error":{"code":400,"message":"bad administrativeArea"}}`))
		}
	}))
	defer srv.Close()
	c, err := New(fakeCredentials(t, srv.URL+"/token"), srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	c.BaseURL = srv.URL
	ctx := context.Background()
	body := purchases.ExternalTransactionBody{
		OriginalPreTaxAmount: purchases.Price{PriceMicros: "1016100000", Currency: "INR"},
		OriginalTaxAmount:    purchases.Price{PriceMicros: "182900000", Currency: "INR"},
		TransactionTime:      "2026-11-30T10:00:00Z",
		OneTimeTransaction:   &purchases.OneTimeExternalTransaction{ExternalTransactionToken: "tok"},
		UserTaxAddress:       purchases.ExternalTransactionAddress{RegionCode: "IN", AdministrativeArea: "KERALA"},
	}
	res, err := c.CreateExternalTransaction(ctx, "app.dashuri", "dsh_1", body)
	if err != nil || res.TransactionState != "TRANSACTION_REPORTED" || !res.TestPurchase {
		t.Fatalf("%+v %v", res, err)
	}
	if gotPath != "/androidpublisher/v3/applications/app.dashuri/externalTransactions" || gotQuery != "dsh_1" {
		t.Fatalf("path %s ?%s", gotPath, gotQuery)
	}
	if gotBody["userTaxAddress"].(map[string]any)["administrativeArea"] != "KERALA" {
		t.Fatalf("body %+v", gotBody)
	}
	status = http.StatusConflict
	if _, err := c.CreateExternalTransaction(ctx, "app.dashuri", "dsh_1", body); !errors.Is(err, purchases.ErrExternalTxExists) {
		t.Fatalf("409 → %v", err)
	}
	status = http.StatusBadRequest
	if _, err := c.CreateExternalTransaction(ctx, "app.dashuri", "dsh_1", body); !errors.Is(err, purchases.ErrExternalTxRejected) {
		t.Fatalf("400 → %v", err)
	}
	status = http.StatusServiceUnavailable
	if _, err := c.CreateExternalTransaction(ctx, "app.dashuri", "dsh_1", body); err == nil ||
		errors.Is(err, purchases.ErrExternalTxRejected) || errors.Is(err, purchases.ErrExternalTxExists) {
		t.Fatalf("503 must be retryable: %v", err)
	}
	status = http.StatusOK
	if _, err := c.RefundExternalTransaction(ctx, "app.dashuri", "dsh_1", purchases.ExternalRefundBody{RefundTime: "2026-11-30T11:00:00Z", FullRefund: &struct{}{}}); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/androidpublisher/v3/applications/app.dashuri/externalTransactions/dsh_1:refund" {
		t.Fatalf("refund path %s", gotPath)
	}
	if _, ok := gotBody["fullRefund"]; !ok || gotBody["partialRefund"] != nil {
		t.Fatalf("refund body %+v", gotBody)
	}
}
