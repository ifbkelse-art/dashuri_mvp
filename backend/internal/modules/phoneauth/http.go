package phoneauth

import (
	"log/slog"
	"net"
	"net/http"
	"strings"

	"dashuri/backend/internal/platform/httpx"
	"dashuri/backend/internal/platform/routing"
)

// Routes registers the public (unauthenticated) sign-in endpoints.
func Routes(mux *http.ServeMux, s *Service, _ routing.Stack) {
	mux.HandleFunc("POST /v1/auth/phone/allowance", s.handleAllowance)
	mux.HandleFunc("POST /v1/auth/phone/session", s.handleSession)
	if s.d.Hook != nil {
		mux.HandleFunc("POST /internal/auth/before-sms", s.handleBeforeSMS)
	}
}

// handleBeforeSMS serves the Firebase beforeSmsSent function: 204 = send,
// 429 = refuse (daily limit). Any other answer: the function lets the SMS
// through (fail open) and logs an error, so an API problem never blocks
// every sign-in.
func (s *Service) handleBeforeSMS(w http.ResponseWriter, r *http.Request) {
	if err := s.d.Hook.VerifyPush(r.Context(), r.Header.Get("Authorization")); err != nil {
		slog.WarnContext(r.Context(), "before-sms hook rejected", "err", err)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var in allowanceBody
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := s.BeforeSMS(r.Context(), in.Phone); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type allowanceBody struct {
	Phone string `json:"phone"`
}

type sessionBody struct {
	IDToken string `json:"id_token"`
}

func (s *Service) handleAllowance(w http.ResponseWriter, r *http.Request) {
	var in allowanceBody
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := s.Allowance(r.Context(), in.Phone, clientIP(r))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *Service) handleSession(w http.ResponseWriter, r *http.Request) {
	var in sessionBody
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := s.SessionFromFirebase(r.Context(), in.IDToken)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, out)
}

// clientIP is the caller's address for rate limiting. On Cloud Run the
// Google front end appends the real client address as the LAST
// X-Forwarded-For entry; earlier entries are client-supplied and ignored.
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
