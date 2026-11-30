package app

import (
	"dashuri/backend/internal/adapters/postgres"
	"dashuri/backend/internal/adapters/razorpay"
	"dashuri/backend/internal/modules/admin"
	"dashuri/backend/internal/wiring"
)

// wireAdmin builds the admin (finance) module from shared infrastructure.
func wireAdmin(env wiring.Env) *admin.Service { return NewAdminService(env) }

// NewAdminService is also used by the reconcile-ledger job.
func NewAdminService(env wiring.Env) *admin.Service {
	cfg := env.Config
	d := admin.Deps{Rules: env.Rules, Clock: env.Clock, PayoutsEnabled: cfg.PayoutsEnabled}
	d.FinanceStatus = admin.FinanceStatus{
		PaymentsEnabled: cfg.RazorpayEnabled, PayoutsEnabled: cfg.PayoutsEnabled,
		PayoutsConfigured:     cfg.RazorpayXKeyID != "" && cfg.RazorpayXKeySecret != "" && cfg.RazorpayXAccountNumber != "",
		WebhookSecretPresent:  cfg.RazorpayWebhookSecret != "",
		PlayBillingConfigured: cfg.GoogleCredentialsFile != "" && cfg.PlayPackageName != "",
		UserChoiceEnabled:     cfg.PlayAltBillingEnabled,
		WebCheckoutEnabled:    cfg.RazorpayWebCheckout,
	}
	d.PlayServiceFeeBPS, d.AltTaxBPS = cfg.PlayServiceFeeBPS, cfg.PlayAltBillingTaxBPS
	if cfg.RazorpayKeyID != "" {
		d.FinanceStatus.PaymentsMode = razorpay.ModeOf(cfg.RazorpayKeyID)
	}
	if cfg.RazorpayXKeyID != "" {
		d.FinanceStatus.PayoutsMode = razorpay.ModeOf(cfg.RazorpayXKeyID)
	}
	if env.Realtime != nil {
		d.Events = env.Realtime
	}
	if env.Pool != nil {
		d.Repo = postgres.AdminRepo{Pool: env.Pool, Tx: env.Tx}
		d.Console = postgres.AdminConsoleRepo{Pool: env.Pool}
		d.Finance = postgres.AdminFinanceRepo{Pool: env.Pool}
	}
	return admin.NewService(d)
}
