package moderation

import (
	"encoding/json"
	"net/http"
	"time"

	"dashuri/backend/internal/platform/apperr"
	"dashuri/backend/internal/platform/auth"
	"dashuri/backend/internal/platform/httpx"
	"dashuri/backend/internal/platform/idempotency"
	"dashuri/backend/internal/platform/routing"
)

// StrikeRoutes registers the admin moderation endpoints (events, strikes,
// suspensions, dictionary, policy). Moderators read and reverse; only admins
// unsuspend, edit the dictionary and change the policy.
func StrikeRoutes(mux *http.ServeMux, s *Service, mw routing.Stack) {
	staff := func(h http.HandlerFunc) http.Handler {
		return mw.User(auth.Require(h, auth.RoleModerator, auth.RoleAdmin))
	}
	admin := func(h http.HandlerFunc) http.Handler { return mw.User(auth.Require(h, auth.RoleAdmin)) }
	write := func(h http.HandlerFunc, roles ...auth.Role) http.Handler {
		return mw.User(idempotency.Require(mw.Idempotency, auth.Require(h, roles...)))
	}
	mux.Handle("GET /v1/admin/moderation/events", staff(s.handleListEvents))
	mux.Handle("GET /v1/admin/moderation/users", staff(s.handleFlaggedUsers))
	mux.Handle("GET /v1/admin/moderation/users/{userId}", staff(s.handleUserStrikes))
	mux.Handle("POST /v1/admin/moderation/events/{eventId}/reverse", write(s.handleReverseEvent, auth.RoleModerator, auth.RoleAdmin))
	mux.Handle("POST /v1/admin/moderation/users/{userId}/unsuspend", write(s.handleUnsuspend, auth.RoleAdmin))
	mux.Handle("GET /v1/admin/moderation/policy", staff(s.handleGetPolicy))
	mux.Handle("PUT /v1/admin/moderation/policy", write(s.handleUpdatePolicy, auth.RoleAdmin))
	mux.Handle("GET /v1/admin/moderation/terms", admin(s.handleListTerms))
	mux.Handle("POST /v1/admin/moderation/terms", write(s.handleAddTerm, auth.RoleAdmin))
	mux.Handle("POST /v1/admin/moderation/terms/{termId}/enabled", write(s.handleSetTermEnabled, auth.RoleAdmin))
}

func decode[T any](r *http.Request) (T, error) {
	var v T
	if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 16<<10)).Decode(&v); err != nil {
		return v, apperr.Validation(map[string]string{"body": "invalid_json"})
	}
	return v, nil
}

func (s *Service) handleListEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := EventFilter{UserID: q.Get("user_id"), Source: q.Get("source"), Limit: 50}
	if v := q.Get("before"); v != "" {
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			httpx.WriteError(w, r, apperr.Validation(map[string]string{"before": "rfc3339"}))
			return
		}
		f.Before = &t
	}
	out, err := s.ListEvents(r.Context(), f)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"items": out})
}

func (s *Service) handleFlaggedUsers(w http.ResponseWriter, r *http.Request) {
	out, err := s.FlaggedUsers(r.Context(), r.URL.Query().Get("suspended") == "true")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"items": out})
}

func (s *Service) handleUserStrikes(w http.ResponseWriter, r *http.Request) {
	sum, ev, err := s.UserStrikes(r.Context(), r.PathValue("userId"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"summary": sum, "events": ev})
}

type reasonBody struct {
	Reason string `json:"reason"`
}

func (s *Service) handleReverseEvent(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	in, err := decode[reasonBody](r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := s.ReverseEvent(r.Context(), p, r.PathValue("eventId"), in.Reason)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, out)
}

func (s *Service) handleUnsuspend(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	in, err := decode[reasonBody](r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := s.Unsuspend(r.Context(), p, r.PathValue("userId"), in.Reason)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, out)
}

func (s *Service) handleGetPolicy(w http.ResponseWriter, r *http.Request) {
	out, err := s.GetPolicy(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, out)
}

func (s *Service) handleUpdatePolicy(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	in, err := decode[StrikePolicy](r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := s.UpdatePolicy(r.Context(), p, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, out)
}

func (s *Service) handleListTerms(w http.ResponseWriter, r *http.Request) {
	out, err := s.ListTerms(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"items": out})
}

func (s *Service) handleAddTerm(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	in, err := decode[BlockedTerm](r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := s.AddTerm(r.Context(), p, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 201, out)
}

func (s *Service) handleSetTermEnabled(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.FromContext(r.Context())
	in, err := decode[struct {
		Enabled bool `json:"enabled"`
	}](r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := s.SetTermEnabled(r.Context(), p, r.PathValue("termId"), in.Enabled)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, out)
}
