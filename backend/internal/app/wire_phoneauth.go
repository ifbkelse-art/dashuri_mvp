package app

import (
	"log/slog"

	"dashuri/backend/internal/adapters/firebase"
	"dashuri/backend/internal/adapters/googleplay"
	"dashuri/backend/internal/adapters/postgres"
	"dashuri/backend/internal/adapters/supabase"
	"dashuri/backend/internal/modules/phoneauth"
	"dashuri/backend/internal/platform/ratelimit"
	"dashuri/backend/internal/wiring"
)

// wirePhoneauth builds phone sign-in (Firebase phone auth + Supabase Auth
// admin). Without FIREBASE_PROJECT_ID, SUPABASE_AUTH_ADMIN_KEY or a database
// the endpoints answer 503 otp_not_configured.
func wirePhoneauth(env wiring.Env) *phoneauth.Service {
	cfg := env.Config
	d := phoneauth.Deps{
		DailyLimit: cfg.OTPDailyLimit,
		Unlimited:  map[string]bool{},
		// 30 allowance checks per IP, then one every 20 s.
		PerIP: ratelimit.NewTokenBucket(1.0/20, 30),
	}
	for _, n := range cfg.OTPUnlimitedNumbers {
		d.Unlimited[n] = true
	}
	if cfg.SMSHookAudience != "" {
		d.Hook = &googleplay.PushVerifier{Audience: cfg.SMSHookAudience, Email: cfg.SMSHookServiceAccount}
		d.HookEnforced = cfg.SMSHookEnforced
	}
	if cfg.FirebaseProjectID != "" {
		d.Tokens = &firebase.IDTokenVerifier{ProjectID: cfg.FirebaseProjectID}
	}
	if env.Pool != nil {
		d.Allowance = postgres.SMSAllowance{Pool: env.Pool}
		if cfg.SupabaseURL != "" && cfg.SupabaseAuthAdminKey != "" {
			d.Sessions = supabase.AuthAdmin{
				BaseURL: cfg.SupabaseURL, APIKey: cfg.SupabaseAuthAdminKey,
				Lookup: postgres.PhoneUserLookup{Pool: env.Pool}, Client: env.HTTP,
			}
		}
	}
	if d.Tokens == nil || d.Sessions == nil {
		slog.Warn("phone sign-in not configured: needs FIREBASE_PROJECT_ID, SUPABASE_AUTH_ADMIN_KEY and a database")
	}
	return phoneauth.NewService(d)
}
