package payouts

import (
	"context"
	"net/http"

	"dashuri/backend/internal/platform/auth"
	"dashuri/backend/internal/platform/httpx"
	"dashuri/backend/internal/platform/idempotency"
	"dashuri/backend/internal/platform/routing"
)

// Routes registers this module's endpoints. Handlers only decode, validate,
// call the service and encode; no business logic lives here.
func Routes(mux *http.ServeMux, s *Service, mw routing.Stack) {
	host := func(h http.HandlerFunc) http.HandlerFunc { return auth.Require(h, auth.RoleHost) }
	mux.Handle("POST /v1/host/withdrawals", mw.User(idempotency.Require(mw.Idempotency, host(s.handleRequestWithdrawal))))
	mux.Handle("GET /v1/host/withdrawals", mw.User(host(s.handleListWithdrawals)))
	mux.Handle("POST /v1/host/withdrawals/{id}/cancel", mw.User(idempotency.Require(mw.Idempotency, host(s.handleCancelWithdrawal))))
	mux.Handle("GET /v1/host/payout-method", mw.User(host(s.handleGetPayoutMethod)))
	mux.Handle("PUT /v1/host/payout-method", mw.User(idempotency.Require(mw.Idempotency, host(s.handleSetPayoutMethod))))
	mux.Handle("POST /v1/webhooks/razorpayx", mw.Webhook(s.handleProviderWebhook))

	// Finance staff. Viewing: finance or admin. Anything that moves money or
	// unlocks a payout destination: finance only, idempotent, audited.
	view := func(h http.HandlerFunc) http.HandlerFunc { return auth.Require(h, auth.RoleFinance, auth.RoleAdmin) }
	act := func(h http.HandlerFunc) http.Handler {
		return mw.User(idempotency.Require(mw.Idempotency, auth.Require(h, auth.RoleFinance)))
	}
	mux.Handle("GET /v1/admin/finance/withdrawals", mw.User(view(s.handleAdminListWithdrawals)))
	mux.Handle("GET /v1/admin/finance/withdrawals/{id}", mw.User(view(s.handleAdminWithdrawal)))
	mux.Handle("POST /v1/admin/finance/withdrawals/{id}/approve", act(s.decision(s.ApproveWithdrawal, false)))
	mux.Handle("POST /v1/admin/finance/withdrawals/{id}/reject", act(s.decision(s.RejectWithdrawal, true)))
	mux.Handle("POST /v1/admin/finance/withdrawals/{id}/retry", act(s.decision(s.RetryWithdrawal, true)))
	mux.Handle("POST /v1/admin/finance/withdrawals/{id}/release", act(s.decision(s.ReleaseWithdrawal, true)))
	mux.Handle("POST /v1/admin/finance/withdrawals/{id}/sync", act(s.handleSyncWithdrawal))
	// Manual payouts (PAYOUT_PROVIDER=manual): record the bank transfer.
	mux.Handle("POST /v1/admin/finance/withdrawals/{id}/mark-paid", act(s.manualSettlement(s.MarkPaid, true)))
	mux.Handle("POST /v1/admin/finance/withdrawals/{id}/mark-failed", act(s.manualSettlement(s.MarkFailed, false)))
	mux.Handle("GET /v1/admin/finance/beneficiaries", mw.User(view(s.handleAdminBeneficiaries)))
	mux.Handle("POST /v1/admin/finance/beneficiaries/{hostId}/review", act(s.handleReviewBeneficiary))
}

func (s *Service) handleRequestWithdrawal(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	var in WithdrawalRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if errs := in.validate(); len(errs) > 0 {
		httpx.WriteError(w, r, validationError(errs))
		return
	}
	out, err := s.RequestWithdrawal(r.Context(), p, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 201, out)
}

func (s *Service) handleListWithdrawals(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	page, err := parsePage(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := s.ListWithdrawals(r.Context(), p, page)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, out)
}

func (s *Service) handleCancelWithdrawal(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	out, err := s.CancelWithdrawal(r.Context(), p, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, out)
}

func (s *Service) handleGetPayoutMethod(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	out, err := s.GetPayoutMethod(r.Context(), p)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, out)
}

func (s *Service) handleSetPayoutMethod(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	var in PayoutMethodRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	in.normalize()
	if errs := in.validate(); len(errs) > 0 {
		httpx.WriteError(w, r, validationError(errs))
		return
	}
	out, err := s.SetPayoutMethod(r.Context(), p, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, out)
}

func (s *Service) handleProviderWebhook(w http.ResponseWriter, r *http.Request) {
	raw, err := httpx.ReadRaw(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := s.ProviderWebhook(r.Context(), raw, httpx.HeaderMap(r)); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Service) handleAdminListWithdrawals(w http.ResponseWriter, r *http.Request) {
	pg, err := parsePage(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	q := r.URL.Query()
	out, err := s.AdminListWithdrawals(r.Context(), AdminWithdrawalFilter{Status: q.Get("status"), HostID: q.Get("host_id"), Cursor: pg.Cursor, Limit: pg.Limit})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, out)
}

func (s *Service) handleAdminWithdrawal(w http.ResponseWriter, r *http.Request) {
	out, err := s.AdminWithdrawalDetail(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, out)
}

type decisionFunc func(ctx context.Context, staff auth.Principal, id string, in ReviewRequest) (AdminWithdrawalDetail, error)

func (s *Service) decision(fn decisionFunc, noteRequired bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, _ := auth.FromContext(r.Context())
		var in ReviewRequest
		if err := httpx.DecodeJSON(r, &in); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if errs := in.validate(noteRequired); len(errs) > 0 {
			httpx.WriteError(w, r, validationError(errs))
			return
		}
		out, err := fn(r.Context(), p, r.PathValue("id"), in)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		httpx.WriteJSON(w, 200, out)
	}
}

func (s *Service) handleSyncWithdrawal(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	out, err := s.SyncWithdrawal(r.Context(), p, r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, out)
}

func (s *Service) handleAdminBeneficiaries(w http.ResponseWriter, r *http.Request) {
	pg, err := parsePage(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	q := r.URL.Query()
	out, err := s.AdminListBeneficiaries(r.Context(), AdminBeneficiaryFilter{Status: q.Get("status"), HostID: q.Get("host_id"), Cursor: pg.Cursor, Limit: pg.Limit})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, out)
}

func (s *Service) handleReviewBeneficiary(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	var in BeneficiaryReviewRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if errs := in.validate(); len(errs) > 0 {
		httpx.WriteError(w, r, validationError(errs))
		return
	}
	out, err := s.ReviewBeneficiary(r.Context(), p, r.PathValue("hostId"), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, out)
}

type manualFunc func(ctx context.Context, staff auth.Principal, id string, in ManualSettlementRequest) (AdminWithdrawalDetail, error)

func (s *Service) manualSettlement(fn manualFunc, paid bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, _ := auth.FromContext(r.Context())
		var in ManualSettlementRequest
		if err := httpx.DecodeJSON(r, &in); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if errs := in.validate(paid); len(errs) > 0 {
			httpx.WriteError(w, r, validationError(errs))
			return
		}
		out, err := fn(r.Context(), p, r.PathValue("id"), in)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		httpx.WriteJSON(w, 200, out)
	}
}
