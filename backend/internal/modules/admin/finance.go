package admin

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"dashuri/backend/internal/platform/apperr"
	"dashuri/backend/internal/platform/auth"
	"dashuri/backend/internal/platform/httpx"
	"dashuri/backend/internal/platform/idempotency"
	"dashuri/backend/internal/platform/routing"
)

// Finance overview (2026-11-30): cross-cutting read models for the finance
// console that span payments, payouts and reconciliation. Per-order and
// per-withdrawal views and every money-moving action live in the purchases
// and payouts modules.

// FinanceStatus tells the console what is switched on, without secrets.
type FinanceStatus struct {
	PaymentsEnabled       bool   `json:"payments_enabled"`
	PaymentsMode          string `json:"payments_mode"` // test | live | "" (not configured)
	PayoutsEnabled        bool   `json:"payouts_enabled"`
	PayoutsMode           string `json:"payouts_mode"`
	PayoutsConfigured     bool   `json:"payouts_configured"`
	PlayBillingConfigured bool   `json:"play_billing_configured"`
	UserChoiceEnabled     bool   `json:"user_choice_billing_enabled"`
	WebCheckoutEnabled    bool   `json:"web_checkout_enabled"`
	WebhookSecretPresent  bool   `json:"payments_webhook_configured"`
}

type FinanceSummary struct {
	From   time.Time      `json:"from"`
	To     time.Time      `json:"to"`
	Status FinanceStatus  `json:"status"`
	Totals map[string]any `json:"totals"`
	Runs   []ReconRun     `json:"last_runs"`
}

type ReconRun struct {
	Id            string         `json:"id"`
	Kind          string         `json:"kind"`
	StartedAt     time.Time      `json:"started_at"`
	FinishedAt    *time.Time     `json:"finished_at"`
	Status        string         `json:"status"`
	Checked       int            `json:"checked"`
	Discrepancies int            `json:"discrepancies"`
	Summary       map[string]any `json:"summary"`
	Error         *string        `json:"error"`
}

type ReconFinding struct {
	Id         int64          `json:"id"`
	RunId      string         `json:"run_id"`
	Kind       string         `json:"kind"`
	Provider   string         `json:"provider"`
	Reference  string         `json:"reference"`
	Details    map[string]any `json:"details"`
	CreatedAt  time.Time      `json:"created_at"`
	ResolvedAt *time.Time     `json:"resolved_at"`
	ResolvedBy *string        `json:"resolved_by"`
	Resolution *string        `json:"resolution"`
}

type WebhookEvent struct {
	Id          int64      `json:"id"`
	Provider    string     `json:"provider"`
	EventId     string     `json:"event_id"`
	EventType   string     `json:"event_type"`
	EntityId    *string    `json:"entity_id"`
	ReceivedAt  time.Time  `json:"received_at"`
	ProcessedAt *time.Time `json:"processed_at"`
	Outcome     *string    `json:"outcome"`
	Error       *string    `json:"error"`
	Attempts    int        `json:"attempts"`
}

// ErrFindingNotOpen: unknown or already resolved finding.
var ErrFindingNotOpen = errors.New("admin: finding not open")

// FinanceRepository is the read model behind the finance overview
// (internal/adapters/postgres/admin_finance_repo.go).
type FinanceRepository interface {
	FinanceTotals(ctx context.Context, from, to time.Time) (map[string]any, error)
	LastReconRuns(ctx context.Context) ([]ReconRun, error)
	ReconFindings(ctx context.Context, open bool, limit int) ([]ReconFinding, error)
	ResolveFinding(ctx context.Context, id int64, by, resolution string) error
	WebhookEvents(ctx context.Context, provider, outcome string, limit int) ([]WebhookEvent, error)
	FinanceAudit(ctx context.Context, limit int) ([]AuditItem, error)
}

func financeRoutes(mux *http.ServeMux, s *Service, mw routing.Stack) {
	view := func(h http.HandlerFunc) http.Handler {
		return mw.User(auth.Require(h, auth.RoleFinance, auth.RoleAdmin))
	}
	mux.Handle("GET /v1/admin/finance/summary", view(s.handleFinanceSummary))
	mux.Handle("GET /v1/admin/finance/reconciliation", view(s.handleReconFindings))
	mux.Handle("POST /v1/admin/finance/reconciliation/{itemId}/resolve",
		mw.User(idempotency.Require(mw.Idempotency, auth.Require(s.handleResolveFinding, auth.RoleFinance))))
	mux.Handle("GET /v1/admin/finance/webhooks", view(s.handleWebhookEvents))
	mux.Handle("GET /v1/admin/finance/audit", view(s.handleFinanceAudit))
}

func (s *Service) finance() (FinanceRepository, error) {
	if s.deps.Finance == nil {
		return nil, apperr.Unavailable("database_unavailable", "database not configured")
	}
	return s.deps.Finance, nil
}

// GetFinanceSummary: GET /v1/admin/finance/summary?days=N (default 30, max 366).
func (s *Service) GetFinanceSummary(ctx context.Context, days int) (FinanceSummary, error) {
	f, err := s.finance()
	if err != nil {
		return FinanceSummary{}, err
	}
	to := s.deps.Clock.Now()
	from := to.AddDate(0, 0, -days)
	tot, err := f.FinanceTotals(ctx, from, to)
	if err != nil {
		return FinanceSummary{}, apperr.Internal(err)
	}
	// Google's service fee is invoiced by Google, not reported per purchase.
	// These are ESTIMATES from the configured rate (Play Billing), and the
	// same rate minus 4 percentage points on the pre-tax amount for user
	// choice billing. Reconcile them against Google's invoices/earnings reports.
	if bps := s.deps.PlayServiceFeeBPS; bps > 0 {
		if v, ok := tot["google_play_purchases_paise"].(int64); ok {
			tot["estimated_google_fee_play_billing_paise"] = v * bps / 10000
		}
		if v, ok := tot["razorpay_user_choice_purchases_paise"].(int64); ok && s.deps.AltTaxBPS > 0 {
			preTax := v * 10000 / (10000 + s.deps.AltTaxBPS)
			tot["estimated_google_fee_user_choice_paise"] = preTax * max(bps-400, 0) / 10000
		}
		tot["google_fee_estimates_basis_bps"] = bps
	}
	runs, err := f.LastReconRuns(ctx)
	if err != nil {
		return FinanceSummary{}, apperr.Internal(err)
	}
	return FinanceSummary{From: from, To: to, Status: s.deps.FinanceStatus, Totals: tot, Runs: nonNil(runs)}, nil
}

func (s *Service) handleFinanceSummary(w http.ResponseWriter, r *http.Request) {
	days := 30
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 366 {
			httpx.WriteError(w, r, apperr.Validation(map[string]string{"days": "must_be_1_to_366"}))
			return
		}
		days = n
	}
	out, err := s.GetFinanceSummary(r.Context(), days)
	reply(w, r, out, err)
}

func (s *Service) handleReconFindings(w http.ResponseWriter, r *http.Request) {
	f, err := s.finance()
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	limit, err := limitParam(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	open := r.URL.Query().Get("status") != "resolved"
	items, err := f.ReconFindings(r.Context(), open, limit)
	if err != nil {
		httpx.WriteError(w, r, apperr.Internal(err))
		return
	}
	httpx.WriteJSON(w, 200, ListResponse[ReconFinding]{Items: nonNil(items)})
}

type resolveRequest struct {
	Resolution string `json:"resolution"`
}

func (s *Service) handleResolveFinding(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	f, err := s.finance()
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("itemId"), 10, 64)
	if err != nil || id <= 0 {
		httpx.WriteError(w, r, apperr.NotFound("finding"))
		return
	}
	var in resolveRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if n := len(strings.TrimSpace(in.Resolution)); n < 5 || n > 1000 {
		httpx.WriteError(w, r, apperr.Validation(map[string]string{"resolution": "required_5_to_1000_chars"}))
		return
	}
	if err := f.ResolveFinding(r.Context(), id, p.UserID, in.Resolution); errors.Is(err, ErrFindingNotOpen) {
		httpx.WriteError(w, r, apperr.Conflict("finding_not_open", "the finding is unknown or already resolved"))
		return
	} else if err != nil {
		httpx.WriteError(w, r, apperr.Internal(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleWebhookEvents(w http.ResponseWriter, r *http.Request) {
	f, err := s.finance()
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	limit, err := limitParam(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	q := r.URL.Query()
	prov, outcome := q.Get("provider"), q.Get("outcome")
	if prov != "" && prov != "razorpay" && prov != "razorpayx" {
		httpx.WriteError(w, r, apperr.Validation(map[string]string{"provider": "unknown"}))
		return
	}
	if outcome != "" && outcome != "applied" && outcome != "ignored" && outcome != "error" && outcome != "pending" {
		httpx.WriteError(w, r, apperr.Validation(map[string]string{"outcome": "unknown"}))
		return
	}
	items, err := f.WebhookEvents(r.Context(), prov, outcome, limit)
	if err != nil {
		httpx.WriteError(w, r, apperr.Internal(err))
		return
	}
	httpx.WriteJSON(w, 200, ListResponse[WebhookEvent]{Items: nonNil(items)})
}

func (s *Service) handleFinanceAudit(w http.ResponseWriter, r *http.Request) {
	f, err := s.finance()
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	limit, err := limitParam(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, err := f.FinanceAudit(r.Context(), limit)
	if err != nil {
		httpx.WriteError(w, r, apperr.Internal(err))
		return
	}
	httpx.WriteJSON(w, 200, ListResponse[AuditItem]{Items: nonNil(items)})
}
