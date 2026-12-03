package phoneauth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"dashuri/backend/internal/platform/apperr"
)

// ist is the day boundary for the daily limit.
var ist = time.FixedZone("IST", 5*3600+1800)

// Service implements phone sign-in.
type Service struct{ d Deps }

func NewService(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.DailyLimit <= 0 {
		d.DailyLimit = DefaultDailyLimit
	}
	return &Service{d: d}
}

// AllowanceResult is the response to POST /v1/auth/phone/allowance.
type AllowanceResult struct {
	Allowed        bool `json:"allowed"`
	RemainingToday int  `json:"remaining_today"`
	DailyLimit     int  `json:"daily_limit"`
}

var indianMobileRE = regexp.MustCompile(`^[6-9][0-9]{9}$`)

// NormalizePhone accepts "+91XXXXXXXXXX", "91XXXXXXXXXX" or the 10 digits
// (spaces and dashes ignored) and returns the E.164 form. Only Indian mobile
// numbers are accepted (D-02).
func NormalizePhone(in string) (e164 string, ok bool) {
	s := strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(strings.TrimSpace(in))
	s = strings.TrimPrefix(s, "+")
	if len(s) == 12 && strings.HasPrefix(s, "91") {
		s = s[2:]
	}
	if !indianMobileRE.MatchString(s) {
		return "", false
	}
	return "+91" + s, true
}

// PhoneHash is how the daily counter stores a number (no raw phone numbers
// outside auth.users).
func PhoneHash(e164 string) string {
	h := sha256.Sum256([]byte("dashuri-sms-allowance|" + e164))
	return hex.EncodeToString(h[:])
}

func notConfigured() error {
	return apperr.Unavailable("otp_not_configured", "phone sign-in is not configured")
}

func rateLimited(code, detail string) error {
	return &apperr.Error{Kind: apperr.KindRateLimited, Code: code, Detail: detail}
}

func last4(e164 string) string { return e164[len(e164)-4:] }

// Allowance records one SMS for phone if today's limit allows it. The client
// calls it right before asking Firebase to send a code.
func (s *Service) Allowance(ctx context.Context, phone, clientIP string) (AllowanceResult, error) {
	e164, ok := NormalizePhone(phone)
	if !ok {
		return AllowanceResult{}, apperr.Validation(map[string]string{"phone": "invalid_indian_mobile"})
	}
	if s.d.Allowance == nil {
		return AllowanceResult{}, notConfigured()
	}
	if s.d.PerIP != nil && !s.d.PerIP.Allow("ip|"+clientIP) {
		return AllowanceResult{}, rateLimited("rate_limited", "too many requests; try again later")
	}
	if s.d.Unlimited[e164] {
		return AllowanceResult{Allowed: true, RemainingToday: s.d.DailyLimit, DailyLimit: s.d.DailyLimit}, nil
	}
	day := s.d.Now().In(ist)
	if s.d.HookEnforced {
		// Firebase's hook counts the SMS; here we only look, so the app can
		// show the daily-limit message before asking Firebase.
		left, err := s.d.Allowance.Peek(ctx, PhoneHash(e164), day, s.d.DailyLimit)
		if err != nil {
			slog.ErrorContext(ctx, "sms allowance peek failed", "phone_last4", last4(e164), "err", err)
			return AllowanceResult{}, apperr.Internal(err)
		}
		if left <= 0 {
			return AllowanceResult{}, rateLimited("otp_daily_limit", "this number has used today's sign-in codes; try again tomorrow")
		}
		return AllowanceResult{Allowed: true, RemainingToday: left, DailyLimit: s.d.DailyLimit}, nil
	}
	remaining, ok, err := s.d.Allowance.Take(ctx, PhoneHash(e164), day, s.d.DailyLimit)
	if err != nil {
		slog.ErrorContext(ctx, "sms allowance failed", "phone_last4", last4(e164), "err", err)
		return AllowanceResult{}, apperr.Internal(err)
	}
	if !ok {
		return AllowanceResult{}, rateLimited("otp_daily_limit", "this number has used today's sign-in codes; try again tomorrow")
	}
	return AllowanceResult{Allowed: true, RemainingToday: remaining, DailyLimit: s.d.DailyLimit}, nil
}

// BeforeSMS is the hard limit, called by Firebase's beforeSmsSent function
// before it sends a code. Enforced: counts the SMS, or refuses it (429) when
// today's limit is reached. Not enforced: only looks and logs. Numbers
// outside India are refused (SMS region is India only anyway).
func (s *Service) BeforeSMS(ctx context.Context, phone string) error {
	e164, ok := NormalizePhone(phone)
	if !ok {
		return apperr.Validation(map[string]string{"phone": "invalid_indian_mobile"})
	}
	if s.d.Allowance == nil {
		return notConfigured()
	}
	if s.d.Unlimited[e164] {
		return nil
	}
	day := s.d.Now().In(ist)
	if !s.d.HookEnforced {
		left, err := s.d.Allowance.Peek(ctx, PhoneHash(e164), day, s.d.DailyLimit)
		if err != nil {
			return apperr.Internal(err)
		}
		slog.InfoContext(ctx, "before-sms hook (not enforced)", "phone_last4", last4(e164), "left_today", left)
		return nil
	}
	_, ok, err := s.d.Allowance.Take(ctx, PhoneHash(e164), day, s.d.DailyLimit)
	if err != nil {
		slog.ErrorContext(ctx, "sms allowance failed", "phone_last4", last4(e164), "err", err)
		return apperr.Internal(err)
	}
	if !ok {
		slog.WarnContext(ctx, "sms refused by daily limit", "phone_last4", last4(e164))
		return rateLimited("otp_daily_limit", "this number has used today's sign-in codes; try again tomorrow")
	}
	return nil
}

// SessionFromFirebase exchanges a Firebase ID token for a Supabase session.
func (s *Service) SessionFromFirebase(ctx context.Context, idToken string) (Session, error) {
	if strings.TrimSpace(idToken) == "" {
		return Session{}, apperr.Validation(map[string]string{"id_token": "required"})
	}
	if s.d.Tokens == nil || s.d.Sessions == nil {
		return Session{}, notConfigured()
	}
	phone, err := s.d.Tokens.PhoneFromIDToken(ctx, idToken)
	if err != nil {
		if !errors.Is(err, ErrInvalidToken) {
			slog.WarnContext(ctx, "firebase token check failed", "err", err)
		}
		return Session{}, apperr.Unauthenticated("invalid or expired phone verification")
	}
	e164, ok := NormalizePhone(phone)
	if !ok {
		return Session{}, apperr.Validation(map[string]string{"phone": "invalid_indian_mobile"})
	}
	sess, err := s.d.Sessions.SessionForPhone(ctx, e164)
	switch {
	case err == nil:
		return sess, nil
	case errors.Is(err, ErrUserBlocked):
		return Session{}, apperr.Forbidden("account_banned", "this account is banned")
	default:
		slog.ErrorContext(ctx, "phone session issue failed", "phone_last4", last4(e164), "err", err)
		return Session{}, apperr.Unavailable("otp_session_unavailable", "could not sign you in; try again shortly")
	}
}
