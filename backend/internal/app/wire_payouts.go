package app

import (
	"encoding/base64"

	"dashuri/backend/internal/adapters/manualpayout"
	"dashuri/backend/internal/adapters/postgres"
	"dashuri/backend/internal/adapters/razorpay"
	"dashuri/backend/internal/modules/payouts"
	"dashuri/backend/internal/wiring"
)

// wirePayouts builds the payouts module from shared infrastructure.
func wirePayouts(env wiring.Env) *payouts.Service { return NewPayoutsService(env) }

// NewPayoutsService is also used by the payout jobs. PAYOUTS_ENABLED=false
// answers 503 payouts_not_enabled before any Beans move; without RazorpayX
// credentials the provider is nil and approvals answer 503
// payouts_not_configured.
func NewPayoutsService(env wiring.Env) *payouts.Service {
	cfg := env.Config
	d := payouts.Deps{Rules: env.Rules, Enabled: cfg.PayoutsEnabled, Clock: env.Clock, DefaultMode: cfg.PayoutMode}
	if env.Pool != nil {
		d.Repo = postgres.PayoutsRepo{Pool: env.Pool, Tx: env.Tx}
	}
	if env.Realtime != nil {
		d.Events = env.Realtime
	}
	if cfg.PayoutProvider == payouts.ManualProvider {
		// Finance pays by UPI or bank transfer from the business account and
		// records the UTR. The key was checked by config.Validate.
		key, _ := base64.StdEncoding.DecodeString(cfg.PayoutDataKey)
		provider, err := manualpayout.New(key)
		if err != nil {
			provider = manualpayout.Provider{}
		}
		d.Provider = provider
	} else if cfg.RazorpayXKeyID != "" && cfg.RazorpayXKeySecret != "" && cfg.RazorpayXAccountNumber != "" {
		d.Provider = razorpay.NewPayouts(cfg.RazorpayXKeyID, cfg.RazorpayXKeySecret, cfg.RazorpayXAccountNumber, cfg.RazorpayXWebhookSecret, env.HTTP)
	}
	return payouts.NewService(d)
}
