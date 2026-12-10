package config

import (
	"strings"
	"testing"
)

func validProduction() Config {
	return Config{
		Env: "production", CashfreeEnv: "sandbox", PayoutMode: "IMPS",
		DatabaseURL: "postgres://x", SupabaseURL: "https://x.supabase.co", SupabaseJWKSURL: "https://x/jwks",
		SupabaseIssuer: "https://x/auth/v1", PlayPackageName: "app.dashuri", GoogleCredentialsFile: "/creds.json",
		StreamAPIKey: "k", StreamAPISecret: "s", RealtimeAPIKey: "r",
	}
}

func TestValidProductionConfigPasses(t *testing.T) {
	if err := validProduction().Validate(); err != nil {
		t.Fatal(err)
	}
}

// Regression (2026-11-27): ARRIVAL_PHOTO_AUTO_APPROVE_UNSCANNED could be
// switched on in production, publishing arrival photos that no classifier or
// moderator had checked.
func TestUnscannedArrivalPhotosRefusedInProduction(t *testing.T) {
	c := validProduction()
	c.ArrivalPhotoAutoApproveUnscanned = true
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "ARRIVAL_PHOTO_AUTO_APPROVE_UNSCANNED") {
		t.Fatalf("want refusal, got %v", err)
	}
	for _, env := range []string{"development", "staging"} {
		c.Env = env
		if err := c.Validate(); err != nil {
			t.Fatalf("%s should allow it: %v", env, err)
		}
	}
}

func TestDevJWTSecretRefusedOutsideDevelopment(t *testing.T) {
	c := validProduction()
	c.SupabaseDevJWTSecret = "dev"
	if err := c.Validate(); err == nil {
		t.Fatal("production accepted a dev JWT secret")
	}
}

func TestIssuerRequiredOutsideDevelopment(t *testing.T) {
	c := validProduction()
	c.SupabaseIssuer = ""
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "SUPABASE_JWT_ISSUER") {
		t.Fatalf("want issuer required, got %v", err)
	}
}

func TestRazorpayKeysMatchEnvironment(t *testing.T) {
	c := validProduction()
	c.RazorpayKeyID = "rzp_test_abc"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "production needs a live key") {
		t.Fatalf("production accepted a test key: %v", err)
	}
	c.RazorpayKeyID = "rzp_live_abc"
	if err := c.Validate(); err != nil {
		t.Fatalf("production refused a live key: %v", err)
	}
	c.Env = "staging"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "live keys are only allowed in production") {
		t.Fatalf("staging accepted a live key: %v", err)
	}
	c.RazorpayKeyID = "not_a_key"
	if err := c.Validate(); err == nil {
		t.Fatal("accepted a malformed key")
	}
}

func TestRazorpayEnabledNeedsAllSecrets(t *testing.T) {
	c := validProduction()
	c.RazorpayEnabled, c.RazorpayKeyID, c.RazorpayKeySecret = true, "rzp_live_x", "s"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "RAZORPAY_WEBHOOK_SECRET") {
		t.Fatalf("want webhook secret required, got %v", err)
	}
	c.RazorpayWebhookSecret = "w"
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.PayoutsEnabled = true
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "RAZORPAYX_ACCOUNT_NUMBER") {
		t.Fatalf("want RazorpayX settings required, got %v", err)
	}
}

func TestUserChoiceBillingNeedsTaxRateAndPlayCredentials(t *testing.T) {
	c := validProduction()
	c.PlayAltBillingEnabled = true
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "PLAY_ALT_BILLING_TAX_BPS") {
		t.Fatalf("want tax rate required, got %v", err)
	}
	c.PlayAltBillingTaxBPS = 1800
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.GoogleCredentialsFile = ""
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "GOOGLE_APPLICATION_CREDENTIALS") {
		t.Fatalf("want credentials required, got %v", err)
	}
}

// 1 Dec 2026: call-frame checks can use Stream AI Moderation, which needs no
// Sightengine keys (the Stream key and secret are already required).
func TestModerationProvider(t *testing.T) {
	c := validProduction()
	c.ModerationEnabled = true
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "SIGHTENGINE") {
		t.Fatalf("sightengine (default) needs its keys, got %v", err)
	}
	c.ModerationProvider = "stream"
	if err := c.Validate(); err != nil {
		t.Fatalf("stream needs no Sightengine keys: %v", err)
	}
	c.ModerationProvider = "streem"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "MODERATION_PROVIDER") {
		t.Fatalf("a misspelled provider must be refused, got %v", err)
	}
}

func TestPlayTestPurchasesCreditedOnlyOutsideProduction(t *testing.T) {
	for env, want := range map[string]bool{"development": true, "staging": true, "production": false} {
		if got := CreditTestPurchasesByDefault(env); got != want {
			t.Errorf("%s: got %v, want %v", env, got, want)
		}
	}
	t.Setenv("DASHURI_ENV", "development")
	t.Setenv("PLAY_CREDIT_TEST_PURCHASES", "false")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.PlayCreditTestPurchases {
		t.Fatal("PLAY_CREDIT_TEST_PURCHASES=false not honoured")
	}
	// In production the switch cannot be turned on: the config is refused.
	prod := c
	prod.Env = "production"
	prod.PlayCreditTestPurchases = true
	if err := prod.Validate(); err == nil || !strings.Contains(err.Error(), "PLAY_CREDIT_TEST_PURCHASES") {
		t.Fatalf("production with test credits: %v", err)
	}
}
