package purchases

import (
	"net/http"
	"strconv"

	"dashuri/backend/internal/platform/apperr"
	"dashuri/backend/internal/platform/auth"
	"dashuri/backend/internal/platform/httpx"
	"dashuri/backend/internal/platform/idempotency"
	"dashuri/backend/internal/platform/routing"
)

// Routes registers this module's endpoints. Handlers only decode, validate,
// call the service and encode; no business logic lives here.
func Routes(mux *http.ServeMux, s *Service, mw routing.Stack) {
	mux.Handle("GET /v1/purchases/packages", mw.User(s.handleListDiamondPackages))
	mux.Handle("GET /v1/purchases/history", mw.User(s.handlePurchaseHistory))

	// Google Play Billing.
	mux.Handle("POST /v1/purchases/google-play", mw.User(idempotency.Require(mw.Idempotency, s.handleVerifyGooglePlayPurchase)))
	mux.Handle("POST /v1/webhooks/google-play/rtdn", mw.Webhook(s.handleGooglePlayNotification))

	// Gateway checkout (Razorpay). Provider-neutral paths.
	mux.Handle("POST /v1/purchases/orders", mw.User(idempotency.Require(mw.Idempotency, s.handleCreateGatewayOrder)))
	mux.Handle("GET /v1/purchases/orders/{orderId}", mw.User(s.handleGetGatewayOrder))
	mux.Handle("POST /v1/purchases/orders/{orderId}/verify", mw.User(idempotency.Require(mw.Idempotency, s.handleVerifyGatewayPayment)))
	mux.Handle("POST /v1/webhooks/razorpay", mw.Webhook(s.handleGatewayWebhook))

	// Finance (staff). Refunds move money: finance role only, idempotent, audited.
	fin := func(h http.HandlerFunc) http.HandlerFunc { return auth.Require(h, auth.RoleFinance, auth.RoleAdmin) }
	mux.Handle("GET /v1/admin/finance/payments", mw.User(fin(s.handleAdminListOrders)))
	mux.Handle("GET /v1/admin/finance/payments/{orderId}", mw.User(fin(s.handleAdminOrderDetail)))
	mux.Handle("POST /v1/admin/finance/payments/{orderId}/sync", mw.User(idempotency.Require(mw.Idempotency, fin(s.handleAdminSyncOrder))))
	mux.Handle("POST /v1/admin/finance/payments/{orderId}/refunds", mw.User(idempotency.Require(mw.Idempotency, auth.Require(s.handleAdminRefund, auth.RoleFinance))))
	mux.Handle("GET /v1/admin/finance/purchases", mw.User(fin(s.handleAdminCredits)))
	mux.Handle("GET /v1/admin/finance/play-reports", mw.User(fin(s.handleAdminAltReports)))
	mux.Handle("POST /v1/admin/finance/play-reports/{reportId}/retry", mw.User(idempotency.Require(mw.Idempotency, auth.Require(s.handleAdminRetryAltReport, auth.RoleFinance))))

	// Legacy Cashfree rail (disabled unless CASHFREE_ENABLED).
	mux.Handle("POST /v1/purchases/cashfree/orders", mw.User(idempotency.Require(mw.Idempotency, s.handleCreateCashfreeOrder)))
	mux.Handle("GET /v1/purchases/cashfree/orders/{orderId}", mw.User(s.handleGetCashfreeOrder))
	mux.Handle("POST /v1/webhooks/cashfree", mw.Webhook(s.handleCashfreeWebhook))
}

func (s *Service) handleListDiamondPackages(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	out, err := s.ListDiamondPackages(r.Context(), p)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, out)
}

func parseLimit(r *http.Request, def int) (int, error) {
	v := r.URL.Query().Get("limit")
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > 100 {
		return 0, apperr.Validation(map[string]string{"limit": "must_be_1_to_100"})
	}
	return n, nil
}

func (s *Service) handlePurchaseHistory(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	limit, err := parseLimit(r, 20)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := s.PurchaseHistory(r.Context(), p, r.URL.Query().Get("cursor"), limit)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, out)
}

func (s *Service) handleCreateGatewayOrder(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	var in CreateGatewayOrderRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if errs := in.validate(); len(errs) > 0 {
		httpx.WriteError(w, r, validationError(errs))
		return
	}
	out, err := s.CreateGatewayOrder(r.Context(), p, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 201, out)
}

func (s *Service) handleGetGatewayOrder(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	out, err := s.GetGatewayOrder(r.Context(), p, r.PathValue("orderId"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, out)
}

func (s *Service) handleVerifyGatewayPayment(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	var in VerifyGatewayPaymentRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if errs := in.validate(); len(errs) > 0 {
		httpx.WriteError(w, r, validationError(errs))
		return
	}
	out, err := s.VerifyGatewayPayment(r.Context(), p, r.PathValue("orderId"), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, out)
}

func (s *Service) handleGatewayWebhook(w http.ResponseWriter, r *http.Request) {
	raw, err := httpx.ReadRaw(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := s.GatewayWebhook(r.Context(), raw, httpx.HeaderMap(r)); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Service) handleAdminListOrders(w http.ResponseWriter, r *http.Request) {
	limit, err := parseLimit(r, 50)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	q := r.URL.Query()
	out, err := s.AdminListOrders(r.Context(), AdminOrderFilter{State: q.Get("state"), Channel: q.Get("channel"),
		Reporting: q.Get("reporting"), Query: q.Get("q"), Cursor: q.Get("cursor"), Limit: limit})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, out)
}

func (s *Service) handleAdminOrderDetail(w http.ResponseWriter, r *http.Request) {
	out, err := s.AdminOrderDetail(r.Context(), r.PathValue("orderId"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, out)
}

func (s *Service) handleAdminSyncOrder(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	out, err := s.SyncGatewayOrder(r.Context(), p, r.PathValue("orderId"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, out)
}

func (s *Service) handleAdminRefund(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	var in RefundRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if errs := in.validate(); len(errs) > 0 {
		httpx.WriteError(w, r, validationError(errs))
		return
	}
	out, err := s.RefundGatewayOrder(r.Context(), p, r.PathValue("orderId"), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 201, out)
}

func (s *Service) handleVerifyGooglePlayPurchase(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	var in VerifyGooglePlayRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if errs := in.validate(); len(errs) > 0 {
		httpx.WriteError(w, r, validationError(errs))
		return
	}
	out, err := s.VerifyGooglePlayPurchase(r.Context(), p, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, out)
}

func (s *Service) handleGooglePlayNotification(w http.ResponseWriter, r *http.Request) {
	raw, err := httpx.ReadRaw(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := s.GooglePlayNotification(r.Context(), raw, httpx.HeaderMap(r)); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleCreateCashfreeOrder(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	var in CreateCashfreeOrderRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if errs := in.validate(); len(errs) > 0 {
		httpx.WriteError(w, r, validationError(errs))
		return
	}
	out, err := s.CreateCashfreeOrder(r.Context(), p, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 201, out)
}

func (s *Service) handleGetCashfreeOrder(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	out, err := s.GetCashfreeOrder(r.Context(), p, r.PathValue("orderId"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, out)
}

func (s *Service) handleCashfreeWebhook(w http.ResponseWriter, r *http.Request) {
	raw, err := httpx.ReadRaw(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := s.CashfreeWebhook(r.Context(), raw, httpx.HeaderMap(r)); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleAdminCredits(w http.ResponseWriter, r *http.Request) {
	limit, err := parseLimit(r, 50)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	q := r.URL.Query()
	out, err := s.AdminListCredits(r.Context(), AdminCreditFilter{Provider: q.Get("provider"), Cursor: q.Get("cursor"), Limit: limit})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, out)
}

func (s *Service) handleAdminAltReports(w http.ResponseWriter, r *http.Request) {
	limit, err := parseLimit(r, 100)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, err := s.AdminListAltReports(r.Context(), r.URL.Query().Get("status"), limit)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"items": items})
}

type retryReportRequest struct {
	Note string `json:"note"`
}

func (s *Service) handleAdminRetryAltReport(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	var in retryReportRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(in.Note) < 5 || len(in.Note) > 500 {
		httpx.WriteError(w, r, validationError(map[string]string{"note": "required_5_to_500_chars"}))
		return
	}
	if err := s.RetryAltBillingReport(r.Context(), p, r.PathValue("reportId"), in.Note); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
