// Package config loads settings from environment variables. Secrets come
// from Google Secret Manager mounted as env vars on Cloud Run; nothing secret
// has a default value.
package config

import (
	"encoding/base64"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Env             string // development | staging | production
	Port            string
	DatabaseURL     string // Supabase Postgres via the pooler; dedicated `api_service` role (not the service-role key)
	SupabaseURL     string
	SupabaseJWKSURL string
	SupabaseIssuer  string
	// SupabaseDevJWTSecret verifies HS256 tokens from a local `supabase start`
	// stack. Refused outside development.
	SupabaseDevJWTSecret string
	ShutdownTimeout      time.Duration
	PayoutsEnabled       bool // PAYOUTS_ENABLED: host withdrawals (needs RazorpayX activation; see docs/payments/RAZORPAY.md)
	SupportEmail         string

	// Google Play Billing (Diamond purchases; one of two providers).
	PlayPackageName string
	// GoogleCredentialsFile is a service-account JSON file with the Android
	// Publisher scope (mounted from Secret Manager). Empty disables Play
	// verification and alternative-billing reporting. Also used by FCM.
	GoogleCredentialsFile string
	// PlayRTDNAudience is the OIDC audience configured on the Pub/Sub push subscription.
	PlayRTDNAudience string
	// PlayRTDNServiceAccount is the push subscription's service-account email.
	PlayRTDNServiceAccount string

	// Scheduled jobs in the API process (docs/architecture/SCHEDULED_JOBS.md).
	// JobsTickAudience / JobsTickServiceAccount: the OIDC audience and the
	// Cloud Scheduler service account allowed to call POST /internal/jobs/tick.
	// Both empty = tick endpoint off (404).
	JobsTickAudience       string
	JobsTickServiceAccount string

	// Firebase "before SMS" hook (checklist #17). SMSHookAudience /
	// SMSHookServiceAccount: OIDC audience and the function's service account
	// allowed to call POST /internal/auth/before-sms (both empty = endpoint
	// off). SMSHookEnforced: the hook counts SMS and the app's allowance
	// check only looks; turn on only after Firebase calls the hook.
	SMSHookAudience       string
	SMSHookServiceAccount string
	SMSHookEnforced       bool
	// JobsRequestSweep runs the call/host sweeps (at most every 5 s) while API
	// traffic is flowing, so ring timeouts and in-call balance checks stay
	// timely between ticks. Default on; JOBS_REQUEST_SWEEP=false turns it off.
	JobsRequestSweep bool

	// Google Play user choice billing (India): Razorpay as the alternative
	// billing system. When true, a Razorpay order from the Android app must
	// carry the external transaction token Google Play issued after the user
	// chose the alternative, and every paid order is reported to Google with
	// externalTransactions.create within 24 hours.
	PlayAltBillingEnabled bool
	// PlayAltBillingTaxBPS is the GST rate (basis points, e.g. 1800) used to
	// split the GST-inclusive Diamond price into the pre-tax and tax amounts
	// Google's report requires. No default: your CA must confirm it.
	PlayAltBillingTaxBPS int64
	// PlayServiceFeeBPS is Google's service fee rate (e.g. 1500) used only for
	// fee ESTIMATES in the finance console. 0 = no estimate.
	PlayServiceFeeBPS int64
	// RazorpayWebCheckout allows Razorpay orders WITHOUT a Play token (web
	// checkout outside the Android app). Off by default.
	RazorpayWebCheckout bool
	// PlayCreditTestPurchases credits Google Play licence-tester purchases.
	// Default: true outside production, false in production (audit P1-1).
	// PLAY_CREDIT_TEST_PURCHASES can turn it off outside production; turning
	// it on in production is refused by Validate (the server does not start),
	// because a free test pack must never become withdrawable Beans.
	PlayCreditTestPurchases bool
	// HealthchecksPingKey (secret, Secret Manager healthchecks-ping-key)
	// turns on dead-man-switch pings to Healthchecks.io, a monitoring path
	// outside Google Cloud (internal/platform/healthping). Empty: off.
	HealthchecksPingKey string
	// Razorpay Payments: Diamond purchases (30 Nov 2026). Secrets come from
	// Secret Manager; test keys (rzp_test_) outside production, live keys
	// (rzp_live_) only in production.
	RazorpayEnabled       bool
	RazorpayKeyID         string // public key id, sent to the checkout
	RazorpayKeySecret     string // secret
	RazorpayWebhookSecret string // secret (dashboard webhook secret, not the key secret)

	// RazorpayX: host payouts. Used only when PAYOUTS_ENABLED. Live payouts
	// also need the server's outbound IP on the RazorpayX allowlist.
	RazorpayXKeyID         string
	RazorpayXKeySecret     string // secret
	RazorpayXAccountNumber string // business account payouts are debited from
	RazorpayXWebhookSecret string // secret
	PayoutMode             string // IMPS (default) | NEFT | RTGS (bank accounts; UPI ids always use UPI)
	// PayoutProvider: "razorpayx" (default; payouts through the RazorpayX API)
	// or "manual" (finance pays by UPI from the business bank account and
	// records the UTR in the console; UPI ids only). 2 Dec 2026.
	PayoutProvider string
	// PayoutDataKey (PAYOUT_DATA_KEY, base64 of 32 bytes) encrypts bank
	// account details for manual payouts. Empty: UPI ids only.
	PayoutDataKey string
	// PayoutFeeBps (PAYOUT_FEE_BPS, default 500 = 5%) is the processing fee
	// taken from each host withdrawal. 0 turns it off.
	PayoutFeeBps int64
	// UnverifiedHostCallLimit (UNVERIFIED_HOST_CALL_LIMIT, default 5): calls
	// a host may take before they must be verified. 0 means no limit.
	UnverifiedHostCallLimit int

	// Cashfree PG (legacy rail; production application rejected). Off by default.
	CashfreeEnabled      bool
	CashfreeEnv          string // sandbox | production
	CashfreeClientID     string // secret
	CashfreeClientSecret string // secret
	CashfreeAPIVersion   string
	CashfreeReturnURL    string // https deep link the PG redirects to after payment (optional)

	// Stream Video (ADR-005, founder decision F2).
	StreamAPIKey    string // public key (also given to clients with call tokens)
	StreamAPISecret string // secret: signs user tokens and verifies webhooks

	// Supabase Realtime broadcast from the server (ADR-006).
	RealtimeAPIKey string // secret

	// Nudity moderation during the first 3 minutes of each call (S7).
	ModerationEnabled bool
	SightengineUser   string // secret
	SightengineSecret string // secret
	// ModerationProvider for call frames: "stream" (Stream AI Moderation,
	// uses STREAM_API_KEY/SECRET and the STREAM_MODERATION_CONFIG policy) or
	// "sightengine" (default, for existing deployments).
	ModerationProvider string
	// StreamModerationConfig is the Stream moderation policy key
	// (default dashuri_call_frames).
	StreamModerationConfig string

	// Push (FCM HTTP v1). Uses GoogleCredentialsFile for auth.
	FCMProjectID string
	// FCMCredentials: "metadata" sends with the Cloud Run runtime service
	// account (no key file; needs FCM_PROJECT_ID). Empty: the key file in
	// GOOGLE_APPLICATION_CREDENTIALS, as before.
	FCMCredentials string

	// DiscoveryVerifiedBoostXP is the Verified Host ranking signal in the
	// "recommended" discovery sort, as an XP-equivalent bonus (0 = off).
	// Non-verified hosts are never excluded by it.
	DiscoveryVerifiedBoostXP int64

	// Supabase Storage signing key (BE-identity): issues signed upload and
	// read URLs for the private profile-photos bucket. Server only; empty
	// makes photo uploads return 503 storage_not_configured.
	StorageServiceKey string // secret

	// EXPERIMENT — Dashuri Reels (docs/reels). Off by default: every Reels
	// endpoint answers 503 reels_disabled and nothing else changes.
	ReelsEnabled bool
	// ReelsGuideCreatorID is the account whose reels are the app guides, shown
	// first in For you until each viewer has watched them. Empty = none.
	ReelsGuideCreatorID string
	// ReelsVideoProvider receives new uploads: "r2" (target, default) or
	// "mux" (transition only). Reels stored with the other provider keep
	// being served while its credentials are set.
	ReelsVideoProvider string
	// ReelsMediaJob is the Cloud Run job that processes uploads
	// ("projects/P/locations/L/jobs/J"), started by the API when videos wait.
	ReelsMediaJob     string
	R2AccountID       string
	R2AccessKeyID     string // secret
	R2SecretAccessKey string // secret
	R2Bucket          string
	R2Endpoint        string // optional override (S3-compatible fake for local testing)
	R2KeepOriginals   bool   // keep reels/<id>/original after processing (default off)

	MuxTokenID               string // secret
	MuxTokenSecret           string // secret
	MuxSigningKeyID          string
	MuxSigningKeyBase64      string // secret (base64 PEM RSA key for signed playback)
	MuxWebhookSecret         string // secret
	ReelsModerationModels    string // Sightengine models per frame
	ReelsModerationFrameSecs int    // seconds between moderation frames

	// EXPERIMENT — unified chat + in-call messaging (docs/chat). Stores the
	// in-call metadata columns (context, call_id, client_message_id). Needs
	// migration 20261123000200 applied FIRST. Off: in-call messages are
	// still delivered, stored as plain chat messages.
	ChatMessageContextEnabled bool

	// Virtual gifts during calls (docs/gifts/VIRTUAL_GIFTS.md). Needs
	// migrations 20261123000200 and 20261126000200 applied FIRST, and
	// CHAT_MESSAGE_CONTEXT_ENABLED (gift lines live in the call's session
	// chat). Default off.
	GiftsEnabled bool
	// Host arrival photos (docs/host/HOST_HOME_SESSION_AND_ARRIVAL_PHOTO.md).
	// Needs migration 20261126000100. Default off.
	ArrivalPhotosEnabled bool
	// HostApprovalRequired (HOST_APPROVAL_REQUIRED, default false): staff
	// approve each host before they can go online.
	HostApprovalRequired bool
	// ArrivalPhotoAutoApproveUnscanned publishes a validated arrival photo
	// without an automated nudity scan when no classifier is configured.
	// Default false: such photos wait for a moderator. Refused in production
	// by Validate (2026-11-27).
	ArrivalPhotoAutoApproveUnscanned bool

	// Phone sign-in (docs/auth/PHONE_OTP.md): Firebase phone auth sends and
	// checks the code; the API verifies the Firebase ID token and issues a
	// Supabase session with the Auth admin API.
	FirebaseProjectID    string // Firebase project id (aud/iss of ID tokens)
	SupabaseAuthAdminKey string // secret: Supabase secret (service role) key
	// OTPDailyLimit is sign-in SMS per number per day (IST); default 3.
	OTPDailyLimit int
	// OTPUnlimitedNumbers skip the daily limit: Firebase test numbers that
	// never receive a real SMS. OTP_UNLIMITED_NUMBERS="+919999999999,…"
	OTPUnlimitedNumbers []string

	// AdminOrigins are the browser origins of the admin web console allowed
	// by CORS (ADMIN_ORIGINS, comma-separated). Empty: CORS off.
	AdminOrigins []string

	// StaffSecretKey (STAFF_SECRET_KEY, base64 of 32 bytes) seals Dashuri
	// Admin authenticator secrets. Empty: derived from PAYOUT_DATA_KEY (a
	// separate HKDF subkey). Neither set: admin sign-in answers 503.
	StaffSecretKey string
}

// Load reads and validates configuration. In production every required
// value must be present; development tolerates gaps so the API can boot.
func Load() (Config, error) {
	c := Config{
		Env:                    get("DASHURI_ENV", "production"), // fail safe: dev relaxations need an explicit DASHURI_ENV=development
		Port:                   get("PORT", "8080"),
		DatabaseURL:            os.Getenv("DATABASE_URL"),
		SupabaseURL:            os.Getenv("SUPABASE_URL"),
		SupabaseJWKSURL:        os.Getenv("SUPABASE_JWKS_URL"),
		SupabaseIssuer:         os.Getenv("SUPABASE_JWT_ISSUER"),
		SupabaseDevJWTSecret:   os.Getenv("SUPABASE_DEV_JWT_SECRET"),
		ShutdownTimeout:        20 * time.Second,
		PayoutsEnabled:         getBool("PAYOUTS_ENABLED", false),
		HostApprovalRequired:   getBool("HOST_APPROVAL_REQUIRED", false),
		SupportEmail:           get("SUPPORT_EMAIL", "support@dashuri.app"),
		PlayPackageName:        os.Getenv("PLAY_PACKAGE_NAME"),
		GoogleCredentialsFile:  os.Getenv("GOOGLE_APPLICATION_CREDENTIALS"),
		PlayRTDNAudience:       os.Getenv("PLAY_RTDN_AUDIENCE"),
		PlayRTDNServiceAccount: os.Getenv("PLAY_RTDN_SERVICE_ACCOUNT"),
		JobsTickAudience:       strings.TrimSpace(os.Getenv("JOBS_TICK_AUDIENCE")),
		JobsTickServiceAccount: strings.TrimSpace(os.Getenv("JOBS_TICK_SERVICE_ACCOUNT")),
		SMSHookAudience:        strings.TrimSpace(os.Getenv("SMS_HOOK_AUDIENCE")),
		SMSHookServiceAccount:  strings.TrimSpace(os.Getenv("SMS_HOOK_SERVICE_ACCOUNT")),
		SMSHookEnforced:        getBool("SMS_HOOK_ENFORCED", false),
		JobsRequestSweep:       os.Getenv("JOBS_REQUEST_SWEEP") != "false",
		PlayAltBillingEnabled:  getBool("PLAY_ALT_BILLING_ENABLED", false),
		PlayAltBillingTaxBPS:   getNonNegativeInt64("PLAY_ALT_BILLING_TAX_BPS", 0),
		RazorpayWebCheckout:    getBool("RAZORPAY_WEB_CHECKOUT_ENABLED", false),
		HealthchecksPingKey:    get("HEALTHCHECKS_PING_KEY", ""),
		PlayServiceFeeBPS:      getNonNegativeInt64("PLAY_SERVICE_FEE_BPS", 0),
		RazorpayEnabled:        getBool("RAZORPAY_ENABLED", false),
		RazorpayKeyID:          os.Getenv("RAZORPAY_KEY_ID"),
		RazorpayKeySecret:      os.Getenv("RAZORPAY_KEY_SECRET"),
		RazorpayWebhookSecret:  os.Getenv("RAZORPAY_WEBHOOK_SECRET"),
		RazorpayXKeyID:         os.Getenv("RAZORPAYX_KEY_ID"),
		RazorpayXKeySecret:     os.Getenv("RAZORPAYX_KEY_SECRET"),
		RazorpayXAccountNumber: os.Getenv("RAZORPAYX_ACCOUNT_NUMBER"),
		RazorpayXWebhookSecret: os.Getenv("RAZORPAYX_WEBHOOK_SECRET"),
		PayoutMode:             get("PAYOUT_MODE", "IMPS"),
		PayoutProvider:         get("PAYOUT_PROVIDER", "razorpayx"),
		PayoutDataKey:          get("PAYOUT_DATA_KEY", ""),
		PayoutFeeBps:           getNonNegativeInt64("PAYOUT_FEE_BPS", 500),
		CashfreeEnabled:        getBool("CASHFREE_ENABLED", false),
		CashfreeEnv:            get("CASHFREE_ENV", "sandbox"),
		CashfreeClientID:       os.Getenv("CASHFREE_CLIENT_ID"),
		CashfreeClientSecret:   os.Getenv("CASHFREE_CLIENT_SECRET"),
		CashfreeAPIVersion:     get("CASHFREE_API_VERSION", "2025-01-01"),
		CashfreeReturnURL:      os.Getenv("CASHFREE_RETURN_URL"),
		StreamAPIKey:           os.Getenv("STREAM_API_KEY"),
		StreamAPISecret:        os.Getenv("STREAM_API_SECRET"),
		RealtimeAPIKey:         os.Getenv("SUPABASE_REALTIME_SERVICE_KEY"),
		ModerationEnabled:      getBool("MODERATION_ENABLED", true),
		SightengineUser:        os.Getenv("SIGHTENGINE_API_USER"),
		SightengineSecret:      os.Getenv("SIGHTENGINE_API_SECRET"),
		ModerationProvider:     get("MODERATION_PROVIDER", "sightengine"),
		StreamModerationConfig: get("STREAM_MODERATION_CONFIG", "dashuri_call_frames"),
		FCMProjectID:           os.Getenv("FCM_PROJECT_ID"),
		FCMCredentials:         strings.TrimSpace(os.Getenv("FCM_CREDENTIALS")),
		StorageServiceKey:      os.Getenv("SUPABASE_STORAGE_SERVICE_KEY"),

		ReelsEnabled:             getBool("REELS_ENABLED", false),
		ReelsGuideCreatorID:      os.Getenv("REELS_GUIDE_CREATOR_ID"),
		ReelsVideoProvider:       get("REELS_VIDEO_PROVIDER", "r2"),
		ReelsMediaJob:            os.Getenv("REELS_MEDIA_JOB"),
		R2AccountID:              os.Getenv("R2_ACCOUNT_ID"),
		R2AccessKeyID:            os.Getenv("R2_ACCESS_KEY_ID"),
		R2SecretAccessKey:        os.Getenv("R2_SECRET_ACCESS_KEY"),
		R2Bucket:                 os.Getenv("R2_BUCKET"),
		R2Endpoint:               os.Getenv("R2_ENDPOINT"),
		R2KeepOriginals:          getBool("R2_KEEP_ORIGINALS", false),
		MuxTokenID:               os.Getenv("MUX_TOKEN_ID"),
		MuxTokenSecret:           os.Getenv("MUX_TOKEN_SECRET"),
		MuxSigningKeyID:          os.Getenv("MUX_SIGNING_KEY_ID"),
		MuxSigningKeyBase64:      os.Getenv("MUX_SIGNING_KEY_PRIVATE"),
		MuxWebhookSecret:         os.Getenv("MUX_WEBHOOK_SECRET"),
		ReelsModerationModels:    os.Getenv("REELS_MODERATION_MODELS"),
		ReelsModerationFrameSecs: getInt("REELS_MODERATION_FRAME_SECONDS", 2),

		ChatMessageContextEnabled: getBool("CHAT_MESSAGE_CONTEXT_ENABLED", false),

		GiftsEnabled:                     getBool("GIFTS_ENABLED", false),
		ArrivalPhotosEnabled:             getBool("ARRIVAL_PHOTOS_ENABLED", false),
		ArrivalPhotoAutoApproveUnscanned: getBool("ARRIVAL_PHOTO_AUTO_APPROVE_UNSCANNED", false),

		AdminOrigins:   getList("ADMIN_ORIGINS"),
		StaffSecretKey: get("STAFF_SECRET_KEY", ""),

		FirebaseProjectID:       strings.TrimSpace(os.Getenv("FIREBASE_PROJECT_ID")),
		SupabaseAuthAdminKey:    strings.TrimSpace(os.Getenv("SUPABASE_AUTH_ADMIN_KEY")),
		OTPDailyLimit:           getInt("OTP_DAILY_LIMIT_PER_NUMBER", 3),
		UnverifiedHostCallLimit: getInt("UNVERIFIED_HOST_CALL_LIMIT", 5),
		OTPUnlimitedNumbers:     getList("OTP_UNLIMITED_NUMBERS"),

		DiscoveryVerifiedBoostXP: getNonNegativeInt64("DISCOVERY_VERIFIED_BOOST_XP", DefaultDiscoveryVerifiedBoostXP),
	}
	c.PlayCreditTestPurchases = getBool("PLAY_CREDIT_TEST_PURCHASES", CreditTestPurchasesByDefault(c.Env))
	return c, c.Validate()
}

// CreditTestPurchasesByDefault: Google Play licence-tester purchases credit
// Diamonds everywhere except production (audit P1-1).
func CreditTestPurchasesByDefault(env string) bool { return env != "production" }

// Validate checks environment-specific requirements.
func (c Config) Validate() error {
	if c.Env != "development" && c.Env != "staging" && c.Env != "production" {
		return fmt.Errorf("config: DASHURI_ENV must be development, staging or production, got %q", c.Env)
	}
	if c.ModerationProvider != "" && c.ModerationProvider != "stream" && c.ModerationProvider != "sightengine" {
		return fmt.Errorf("config: MODERATION_PROVIDER must be stream or sightengine, got %q", c.ModerationProvider)
	}
	if c.CashfreeEnv != "sandbox" && c.CashfreeEnv != "production" {
		return fmt.Errorf("config: CASHFREE_ENV must be sandbox or production")
	}
	if c.PayoutFeeBps > 3000 {
		return fmt.Errorf("config: PAYOUT_FEE_BPS must be 0 to 3000 (30%%)")
	}
	switch c.PayoutMode {
	case "IMPS", "NEFT", "RTGS":
	default:
		return fmt.Errorf("config: PAYOUT_MODE must be IMPS, NEFT or RTGS")
	}
	// Separate credentials per environment: live keys only in production,
	// and production only with live keys.
	for _, k := range []struct{ name, id string }{{"RAZORPAY_KEY_ID", c.RazorpayKeyID}, {"RAZORPAYX_KEY_ID", c.RazorpayXKeyID}} {
		if k.id == "" {
			continue
		}
		live := strings.HasPrefix(k.id, "rzp_live_")
		if !live && !strings.HasPrefix(k.id, "rzp_test_") {
			return fmt.Errorf("config: %s must start with rzp_test_ or rzp_live_", k.name)
		}
		if live && c.Env != "production" {
			return fmt.Errorf("config: %s is a live key; live keys are only allowed in production", k.name)
		}
		if !live && c.Env == "production" {
			return fmt.Errorf("config: %s is a test key; production needs a live key", k.name)
		}
	}
	if c.RazorpayWebCheckout && !c.RazorpayEnabled {
		return fmt.Errorf("config: RAZORPAY_WEB_CHECKOUT_ENABLED needs RAZORPAY_ENABLED")
	}
	if c.RazorpayEnabled && (c.RazorpayKeyID == "" || c.RazorpayKeySecret == "" || c.RazorpayWebhookSecret == "") {
		return fmt.Errorf("config: RAZORPAY_ENABLED needs RAZORPAY_KEY_ID, RAZORPAY_KEY_SECRET and RAZORPAY_WEBHOOK_SECRET")
	}
	if c.PayoutDataKey != "" {
		if k, err := base64.StdEncoding.DecodeString(c.PayoutDataKey); err != nil || len(k) != 32 {
			return fmt.Errorf("config: PAYOUT_DATA_KEY must be base64 of 32 bytes")
		}
	}
	if c.StaffSecretKey != "" {
		if k, err := base64.StdEncoding.DecodeString(c.StaffSecretKey); err != nil || len(k) != 32 {
			return fmt.Errorf("config: STAFF_SECRET_KEY must be base64 of 32 bytes")
		}
	}
	if c.PayoutProvider != "" && c.PayoutProvider != "razorpayx" && c.PayoutProvider != "manual" {
		return fmt.Errorf("config: PAYOUT_PROVIDER must be razorpayx or manual")
	}
	if c.PayoutsEnabled && c.PayoutProvider != "manual" && (c.RazorpayXKeyID == "" || c.RazorpayXKeySecret == "" || c.RazorpayXAccountNumber == "" || c.RazorpayXWebhookSecret == "") {
		return fmt.Errorf("config: PAYOUTS_ENABLED needs RAZORPAYX_KEY_ID, RAZORPAYX_KEY_SECRET, RAZORPAYX_ACCOUNT_NUMBER and RAZORPAYX_WEBHOOK_SECRET")
	}
	if c.PlayAltBillingEnabled {
		if c.PlayAltBillingTaxBPS <= 0 || c.PlayAltBillingTaxBPS >= 10000 {
			return fmt.Errorf("config: PLAY_ALT_BILLING_ENABLED needs PLAY_ALT_BILLING_TAX_BPS (GST rate in basis points, confirmed by your CA)")
		}
		if c.GoogleCredentialsFile == "" || c.PlayPackageName == "" {
			return fmt.Errorf("config: PLAY_ALT_BILLING_ENABLED needs GOOGLE_APPLICATION_CREDENTIALS and PLAY_PACKAGE_NAME (reporting to Google Play)")
		}
	}
	if (c.SMSHookAudience == "") != (c.SMSHookServiceAccount == "") {
		return fmt.Errorf("config: set both SMS_HOOK_AUDIENCE and SMS_HOOK_SERVICE_ACCOUNT, or neither")
	}
	if c.SMSHookEnforced && c.SMSHookAudience == "" {
		return fmt.Errorf("config: SMS_HOOK_ENFORCED needs SMS_HOOK_AUDIENCE and SMS_HOOK_SERVICE_ACCOUNT (otherwise no SMS would be counted)")
	}
	if c.GiftsEnabled && !c.ChatMessageContextEnabled {
		return fmt.Errorf("config: GIFTS_ENABLED requires CHAT_MESSAGE_CONTEXT_ENABLED (gift lines are call-session chat messages)")
	}
	// Arrival photos are shown to customers. In production nothing may be
	// published without moderation (classifier or staff), so publishing
	// unscanned photos is a development/staging convenience only.
	if c.Env == "production" && c.PlayCreditTestPurchases {
		return fmt.Errorf("config: PLAY_CREDIT_TEST_PURCHASES is not allowed in production (test purchases must not add Diamonds)")
	}
	if c.Env == "production" && c.ArrivalPhotoAutoApproveUnscanned {
		return fmt.Errorf("config: ARRIVAL_PHOTO_AUTO_APPROVE_UNSCANNED is not allowed in production (photos must be moderated)")
	}
	if (c.JobsTickAudience == "") != (c.JobsTickServiceAccount == "") {
		return fmt.Errorf("config: set both JOBS_TICK_AUDIENCE and JOBS_TICK_SERVICE_ACCOUNT, or neither")
	}
	for _, n := range c.OTPUnlimitedNumbers {
		if !strings.HasPrefix(n, "+91") || len(n) != 13 {
			return fmt.Errorf("config: OTP_UNLIMITED_NUMBERS entries must be +91XXXXXXXXXX")
		}
	}
	if c.Env == "development" {
		return nil
	}
	if c.SupabaseDevJWTSecret != "" {
		return fmt.Errorf("config: SUPABASE_DEV_JWT_SECRET is only allowed in development")
	}
	required := map[string]string{
		"DATABASE_URL": c.DatabaseURL, "SUPABASE_URL": c.SupabaseURL,
		"SUPABASE_JWKS_URL": c.SupabaseJWKSURL, "SUPABASE_JWT_ISSUER": c.SupabaseIssuer,
		"PLAY_PACKAGE_NAME": c.PlayPackageName, "GOOGLE_APPLICATION_CREDENTIALS": c.GoogleCredentialsFile,
		"STREAM_API_KEY": c.StreamAPIKey, "STREAM_API_SECRET": c.StreamAPISecret,
		"SUPABASE_REALTIME_SERVICE_KEY": c.RealtimeAPIKey,
	}
	if c.CashfreeEnabled {
		required["CASHFREE_CLIENT_ID"] = c.CashfreeClientID
		required["CASHFREE_CLIENT_SECRET"] = c.CashfreeClientSecret
	}
	if c.ModerationEnabled && c.ModerationProvider != "stream" {
		required["SIGHTENGINE_API_USER"] = c.SightengineUser
		required["SIGHTENGINE_API_SECRET"] = c.SightengineSecret
	}
	for name, v := range required {
		if v == "" {
			return fmt.Errorf("config: %s is required in %s", name, c.Env)
		}
	}
	if c.Env == "production" && c.CashfreeEnabled && c.CashfreeEnv != "production" {
		return fmt.Errorf("config: CASHFREE_ENV must be production in production")
	}
	return nil
}

func get(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func getInt(k string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(k)); err == nil && n > 0 {
		return n
	}
	return def
}

// DefaultDiscoveryVerifiedBoostXP ranks a verified host like one with
// 100,000 more lifetime XP (about one level band at levels 2–3).
const DefaultDiscoveryVerifiedBoostXP = 100000

func getNonNegativeInt64(k string, def int64) int64 {
	if n, err := strconv.ParseInt(os.Getenv(k), 10, 64); err == nil && n >= 0 {
		return n
	}
	return def
}

func getBool(k string, def bool) bool {
	if b, err := strconv.ParseBool(os.Getenv(k)); err == nil {
		return b
	}
	return def
}

func getList(k string) []string {
	var out []string
	for _, v := range strings.Split(os.Getenv(k), ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}
