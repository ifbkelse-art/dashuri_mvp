package staff

import (
	"context"
	"net"
	"net/http"
	"strings"

	"dashuri/backend/internal/platform/apperr"
	"dashuri/backend/internal/platform/auth"
	"dashuri/backend/internal/platform/httpx"
	"dashuri/backend/internal/platform/ratelimit"
	"dashuri/backend/internal/platform/routing"
)

// AdminPathPrefix is the only part of the API a staff session can use, and
// app sessions cannot.
const AdminPathPrefix = "/v1/admin/"

// Gate sends /v1/admin/* to the staff middleware and every other path to
// the app middleware. A staff token is therefore never accepted by an app
// endpoint (the app verifier rejects it) and an app token never reaches an
// admin endpoint.
func Gate(appMW, staffMW func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		app, staffH := appMW(next), staffMW(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, AdminPathPrefix) {
				staffH.ServeHTTP(w, r)
				return
			}
			app.ServeHTTP(w, r)
		})
	}
}

// Middleware authenticates a staff session token.
func (s *Service) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || raw == "" {
			httpx.WriteError(w, r, apperr.Unauthenticated("missing bearer token"))
			return
		}
		p, err := s.Authenticate(r.Context(), raw)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), p)))
	})
}

// Routes registers sign-in (public, rate-limited per IP) and the owner's
// staff management (/v1/admin/staff, staff session required).
func Routes(mux *http.ServeMux, s *Service, mw routing.Stack, perIP ratelimit.Limiter) {
	limited := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if perIP != nil && !perIP.Allow("staff-auth:"+clientIP(r)) {
				httpx.WriteError(w, r, apperr.BusinessRule("rate_limited", "Too many attempts. Wait a minute and try again."))
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			h(w, r)
		}
	}
	mux.HandleFunc("POST /v1/staff/auth/login", limited(s.handleLogin))
	mux.HandleFunc("POST /v1/staff/auth/verify", limited(s.handleVerify))
	mux.HandleFunc("POST /v1/staff/auth/setup/start", limited(s.handleSetupStart))
	mux.HandleFunc("POST /v1/staff/auth/setup/complete", limited(s.handleSetupComplete))
	mux.HandleFunc("POST /v1/staff/auth/logout", s.handleLogout)

	mux.Handle("GET /v1/admin/staff", mw.User(s.handleMembers))
	mux.Handle("POST /v1/admin/staff", mw.User(s.handleInvite))
	mux.Handle("POST /v1/admin/staff/{id}/reset", mw.User(s.handleReset))
	mux.Handle("POST /v1/admin/staff/{id}/{action}", mw.User(s.handleAct))
}

type loginBody struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type verifyBody struct {
	Challenge string `json:"challenge"`
	Code      string `json:"code"`
}

type setupBody struct {
	Token    string `json:"token"`
	Password string `json:"password"`
	Code     string `json:"code"`
}

type inviteBody struct {
	Email string `json:"email"`
	Name  string `json:"name"`
}

func writeResult[T any](w http.ResponseWriter, r *http.Request, v T, err error) {
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (s *Service) handleLogin(w http.ResponseWriter, r *http.Request) {
	var in loginBody
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := s.Login(r.Context(), in.Email, in.Password, clientIP(r))
	writeResult(w, r, out, err)
}

func (s *Service) handleVerify(w http.ResponseWriter, r *http.Request) {
	var in verifyBody
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := s.VerifyCode(r.Context(), in.Challenge, in.Code, clientIP(r), r.UserAgent())
	writeResult(w, r, out, err)
}

func (s *Service) handleSetupStart(w http.ResponseWriter, r *http.Request) {
	var in setupBody
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := s.SetupStart(r.Context(), in.Token)
	writeResult(w, r, out, err)
}

func (s *Service) handleSetupComplete(w http.ResponseWriter, r *http.Request) {
	var in setupBody
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := s.SetupComplete(r.Context(), in.Token, in.Password, in.Code, clientIP(r), r.UserAgent())
	writeResult(w, r, out, err)
}

func (s *Service) handleLogout(w http.ResponseWriter, r *http.Request) {
	raw, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if raw != "" {
		if err := s.Logout(r.Context(), raw); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func principal(ctx context.Context) auth.Principal {
	p, _ := auth.FromContext(ctx)
	return p
}

func (s *Service) handleMembers(w http.ResponseWriter, r *http.Request) {
	out, err := s.Members(r.Context(), principal(r.Context()))
	writeResult(w, r, map[string]any{"items": out}, err)
}

func (s *Service) handleInvite(w http.ResponseWriter, r *http.Request) {
	var in inviteBody
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := s.Invite(r.Context(), principal(r.Context()), in.Email, in.Name, clientIP(r))
	writeResult(w, r, out, err)
}

func (s *Service) handleReset(w http.ResponseWriter, r *http.Request) {
	out, err := s.Reset(r.Context(), principal(r.Context()), r.PathValue("id"), clientIP(r))
	writeResult(w, r, out, err)
}

func (s *Service) handleAct(w http.ResponseWriter, r *http.Request) {
	out, err := s.Act(r.Context(), principal(r.Context()), r.PathValue("id"), r.PathValue("action"), clientIP(r))
	writeResult(w, r, out, err)
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		if ip := strings.TrimSpace(parts[len(parts)-1]); ip != "" {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
