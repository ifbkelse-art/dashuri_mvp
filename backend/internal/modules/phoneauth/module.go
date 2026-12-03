// Package phoneauth signs users in with their Indian mobile number through
// Firebase phone authentication (1 Dec 2026), with a per-number daily SMS
// limit, and hands the client a normal Supabase session.
//
// Flow:
//
//	POST /v1/auth/phone/allowance {phone}   → may this number get another SMS
//	                                           today? 429 after the daily limit
//	                                           (default 3). Counts the SMS,
//	                                           unless the hook below is enforced.
//	client → Firebase: send code, check code → Firebase ID token
//	Firebase → beforeSmsSent function → POST /internal/auth/before-sms {phone}
//	                                           the hard limit: counts the SMS
//	                                           and refuses it after the limit.
//	                                           A modified client can't skip it.
//	POST /v1/auth/phone/session {id_token}  → API verifies the token with
//	                                           Google, reads the verified phone
//	                                           number, returns a Supabase session
//
// Firebase sends and checks the code; the API never sees it. The session is
// an ordinary Supabase session (access + refresh token), so everything after
// sign-in is unchanged. Without the hook, the allowance check is the only
// limit and a modified client could skip it (docs/auth/PHONE_OTP.md).
package phoneauth

import (
	"context"
	"errors"
	"time"
)

// DefaultDailyLimit is SMS codes per phone number per day (IST).
const DefaultDailyLimit = 3

// Errors from adapters, mapped to API errors by the service.
var (
	ErrInvalidToken = errors.New("phoneauth: invalid Firebase ID token")
	ErrUserBlocked  = errors.New("phoneauth: user is banned in Supabase Auth")
)

// TokenVerifier checks a Firebase ID token and returns the verified phone
// number (E.164) it was issued for.
type TokenVerifier interface {
	PhoneFromIDToken(ctx context.Context, raw string) (e164 string, err error)
}

// SessionIssuer returns a Supabase session for a verified E.164 number.
type SessionIssuer interface {
	SessionForPhone(ctx context.Context, e164 string) (Session, error)
}

// AllowanceStore counts SMS per phone per day. Take records one more SMS and
// returns how many are left today, or ok=false when the limit is reached
// (nothing is recorded then).
// Peek returns how many are left without recording one.
type AllowanceStore interface {
	Take(ctx context.Context, phoneHash string, day time.Time, limit int) (remaining int, ok bool, err error)
	Peek(ctx context.Context, phoneHash string, day time.Time, limit int) (remaining int, err error)
}

// HookAuth verifies the Google OIDC token the beforeSmsSent function sends
// (googleplay.PushVerifier with the hook's audience and service account).
type HookAuth interface {
	VerifyPush(ctx context.Context, authorization string) error
}

// Limiter is ratelimit.Limiter (kept local to avoid an import cycle).
type Limiter interface {
	Allow(key string) bool
}

// Session is Supabase Auth's token response, passed through to the client.
type Session struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	ExpiresAt    int64  `json:"expires_at,omitempty"`
}

// Deps are this module's ports.
type Deps struct {
	Tokens    TokenVerifier  // nil: 503 otp_not_configured
	Sessions  SessionIssuer  // nil: 503 otp_not_configured
	Allowance AllowanceStore // nil: 503 otp_not_configured
	// DailyLimit is SMS per number per day (OTP_DAILY_LIMIT_PER_NUMBER).
	DailyLimit int
	// Unlimited are E.164 numbers exempt from the daily limit: Firebase
	// test numbers that never receive a real SMS (OTP_UNLIMITED_NUMBERS).
	Unlimited map[string]bool
	// PerIP limits allowance requests per caller IP (in memory, per instance).
	PerIP Limiter
	// Hook authenticates POST /internal/auth/before-sms. nil: the endpoint
	// is not registered (SMS_HOOK_AUDIENCE / SMS_HOOK_SERVICE_ACCOUNT).
	Hook HookAuth
	// HookEnforced (SMS_HOOK_ENFORCED): the hook counts each SMS and refuses
	// it after the limit; the app's allowance check only looks. Turn it on
	// only after Firebase calls the hook, or nothing counts. While off, the
	// hook only looks and logs, so it can be tested safely.
	HookEnforced bool
	Now          func() time.Time
}
