package purchases

import (
	"time"

	"dashuri/backend/internal/modules/economy"
	"dashuri/backend/internal/platform/apperr"
	"dashuri/backend/internal/platform/clock"
)

// Deps are the ports this module needs; wired in internal/app/wire_purchases.go.
type Deps struct {
	Rules  economy.Rules
	Repo   Repository // nil without a database → 503 database_unavailable
	Clock  clock.Clock
	Events Publisher // optional

	// Google Play Billing. Play nil → 503 play_not_configured.
	PackageName string
	Play        PlayDeveloperAPI
	// CreditTestPurchases credits Google Play licence-tester purchases
	// (purchaseType 0, no money changes hands). Off in production, where a
	// free test pack would become real Beans and real payouts (audit P1-1);
	// PLAY_CREDIT_TEST_PURCHASES=true turns it on for a supervised test.
	CreditTestPurchases bool
	Push                PushAuthenticator // nil → RTDN refused (503)

	// Payment gateway (Razorpay). GatewayEnabled false → 503 rail_disabled;
	// Gateway nil (no credentials) → 503 gateway_not_configured.
	GatewayEnabled bool
	Gateway        PaymentGateway
	// GatewayOrderTTL is how long the checkout may use an order (default 30
	// minutes). A payment captured after it still credits: the customer paid.
	GatewayOrderTTL time.Duration
	// MaxOrdersPerHour bounds order creation per user (default 20).
	MaxOrdersPerHour int
	// CheckoutName is shown in the provider checkout (default "Dashuri").
	CheckoutName string

	// Google Play user choice billing (India). AltBillingEnabled false →
	// Razorpay orders from the Android app are refused (alt_billing_disabled).
	AltBillingEnabled bool
	// AltBilling reports alternative transactions to Google Play (nil → the
	// reports stay queued and the reporting job answers 503).
	AltBilling PlayExternalTransactions
	// AltTaxBPS is the GST rate in basis points used to split the
	// GST-inclusive price into pre-tax and tax amounts for Google's report.
	AltTaxBPS int64
	// WebCheckout allows Razorpay orders without a Play token (outside the app).
	WebCheckout bool
	// Cashfree PG (legacy rail, production application rejected; kept for
	// history). CashfreeEnabled false → 503 rail_disabled.
	CashfreeEnabled   bool
	Cashfree          CashfreeAPI
	CashfreeReturnURL string
	// CashfreeOrderTTL is the order expiry (default 30 minutes).
	CashfreeOrderTTL time.Duration
}

func validationError(errs map[string]string) error { return apperr.Validation(errs) }
