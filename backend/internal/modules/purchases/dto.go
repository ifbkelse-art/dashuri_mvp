package purchases

// Wire types for this module. Keep in sync with api/openapi/dashuri.v1.yaml
// and docs/mvp/MVP_DECISIONS_AND_CONTRACT.md §2.4 (additive fields).

type DiamondPackageList struct {
	Items []DiamondPackageItem `json:"items"`
	// Rails enabled on the server: "google_play" (Play configured), "razorpay"
	// (RAZORPAY_ENABLED and keys set), "cashfree" (legacy, CASHFREE_ENABLED).
	Rails []string `json:"rails"`
	// ApproxPaisePerDiamondMilli is the ₹ estimate basis × 1000 (D-07).
	ApproxPaisePerDiamondMilli int64 `json:"approx_paise_per_diamond_milli"`
	// DirectCheckout is present only while paying with Razorpay inside the app
	// is switched on (RAZORPAY_WEB_CHECKOUT_ENABLED). Turning that setting off
	// removes it, and the app hides the Razorpay tab at once.
	DirectCheckout *DirectCheckoutInfo `json:"direct_checkout,omitempty"`
}

// DirectCheckoutInfo describes the direct Razorpay option. BonusBPS is
// always 0 since Economy V2 (10 Dec 2026): packs carry direct_diamonds.
type DirectCheckoutInfo struct {
	BonusBPS int64 `json:"bonus_bps"`
}

type DiamondPackageItem struct {
	ProductId string `json:"product_id"`
	// Diamonds: through Google Play. DirectDiamonds: paying Razorpay directly.
	Diamonds       int64   `json:"diamonds"`
	DirectDiamonds int64   `json:"direct_diamonds"`
	PricePaise     int64   `json:"price_paise"`
	Label          string  `json:"label"`
	Badge          *string `json:"badge"`
	Provisional    bool    `json:"provisional"`
}

type VerifyGooglePlayRequest struct {
	ProductId     string  `json:"product_id"`
	PurchaseToken string  `json:"purchase_token"`
	OrderId       *string `json:"order_id,omitempty"`
}

func (r VerifyGooglePlayRequest) validate() map[string]string {
	errs := map[string]string{}
	if r.ProductId == "" {
		errs["product_id"] = "required"
	}
	if r.PurchaseToken == "" {
		errs["purchase_token"] = "required"
	}
	if len(r.PurchaseToken) > 4096 {
		errs["purchase_token"] = "too_long"
	}
	return errs
}

type PurchaseVerification struct {
	PurchaseId       string `json:"purchase_id"`
	Status           string `json:"status"` // credited | pending | rejected
	DiamondsCredited int64  `json:"diamonds_credited"`
}

type CreateCashfreeOrderRequest struct {
	ProductId string `json:"product_id"`
}

func (r CreateCashfreeOrderRequest) validate() map[string]string {
	errs := map[string]string{}
	if r.ProductId == "" {
		errs["product_id"] = "required"
	}
	if len(r.ProductId) > 100 {
		errs["product_id"] = "too_long"
	}
	return errs
}

type CashfreeOrder struct {
	OrderId          string `json:"order_id"`
	ProductId        string `json:"product_id"`
	AmountPaise      int64  `json:"amount_paise"`
	Diamonds         int64  `json:"diamonds"`
	PaymentSessionId string `json:"payment_session_id"`
	Environment      string `json:"environment"`
	State            string `json:"state"`
	DiamondsCredited int64  `json:"diamonds_credited"`
}

// ---------------------------------------------------------------- gateway (Razorpay)

type CreateGatewayOrderRequest struct {
	ProductId string `json:"product_id"`
	// Channel: "play_user_choice" from the Android app (requires the token and
	// billing state), or "web" (default; only when web checkout is enabled).
	Channel                  string `json:"channel,omitempty"`
	ExternalTransactionToken string `json:"external_transaction_token,omitempty"`
	// BillingState is one of IndiaAdministrativeAreas, e.g. "TAMIL NADU".
	BillingState string `json:"billing_state,omitempty"`
}

func (r CreateGatewayOrderRequest) validate() map[string]string {
	errs := map[string]string{}
	if r.ProductId == "" {
		errs["product_id"] = "required"
	}
	if len(r.ProductId) > 100 {
		errs["product_id"] = "too_long"
	}
	switch r.Channel {
	case "", "web":
		if r.ExternalTransactionToken != "" {
			errs["external_transaction_token"] = "only_for_play_user_choice"
		}
	case "play_user_choice":
		if r.ExternalTransactionToken == "" {
			errs["external_transaction_token"] = "required"
		}
		if len(r.ExternalTransactionToken) > 4096 {
			errs["external_transaction_token"] = "too_long"
		}
		if !validAdministrativeArea(r.BillingState) {
			errs["billing_state"] = "must_be_an_indian_state_or_union_territory"
		}
	default:
		errs["channel"] = "must_be_play_user_choice_or_web"
	}
	return errs
}

// GatewayOrder is what the app needs to open the provider checkout. It never
// contains a secret: key_id is the public key id.
type GatewayOrder struct {
	OrderId          string `json:"order_id"`
	Provider         string `json:"provider"`
	ProviderOrderId  string `json:"provider_order_id"`
	KeyId            string `json:"key_id"`
	ProductId        string `json:"product_id"`
	AmountPaise      int64  `json:"amount_paise"`
	Currency         string `json:"currency"`
	Diamonds         int64  `json:"diamonds"`
	Environment      string `json:"environment"`
	State            string `json:"state"` // created | credited | failed | expired
	RefundState      string `json:"refund_state"`
	Channel          string `json:"channel"`
	DiamondsCredited int64  `json:"diamonds_credited"`
	CheckoutName     string `json:"checkout_name"`
	Description      string `json:"description"`
	// Contact is the buyer's own verified phone (E.164), sent only when the
	// order is created so the Razorpay sheet does not ask for it again.
	Contact string `json:"contact,omitempty"`
}

// VerifyGatewayPaymentRequest carries the checkout success response
// (razorpay_order_id, razorpay_payment_id, razorpay_signature).
type VerifyGatewayPaymentRequest struct {
	ProviderOrderId   string `json:"provider_order_id"`
	ProviderPaymentId string `json:"provider_payment_id"`
	ProviderSignature string `json:"provider_signature"`
}

func (r VerifyGatewayPaymentRequest) validate() map[string]string {
	errs := map[string]string{}
	check := func(field, v string, max int) {
		switch {
		case v == "":
			errs[field] = "required"
		case len(v) > max:
			errs[field] = "too_long"
		}
	}
	check("provider_order_id", r.ProviderOrderId, 64)
	check("provider_payment_id", r.ProviderPaymentId, 64)
	check("provider_signature", r.ProviderSignature, 256)
	return errs
}

// RefundRequest: amount_paise 0 refunds the whole remaining amount.
type RefundRequest struct {
	AmountPaise int64  `json:"amount_paise"`
	Reason      string `json:"reason"`
}

func (r RefundRequest) validate() map[string]string {
	errs := map[string]string{}
	if r.AmountPaise < 0 {
		errs["amount_paise"] = "must_not_be_negative"
	}
	if len(r.Reason) < 5 {
		errs["reason"] = "required"
	}
	if len(r.Reason) > 500 {
		errs["reason"] = "too_long"
	}
	return errs
}

// Page is the list envelope {items, next_cursor}.
type Page[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor,omitempty"`
}
