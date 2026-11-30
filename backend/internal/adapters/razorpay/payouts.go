package razorpay

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"dashuri/backend/internal/modules/payouts"
)

// Payouts implements payouts.PayoutProvider with RazorpayX.
//
// Live-mode requirements (checked by Razorpay, not by this code):
//   - every payout-related API call must come from an allowlisted IP
//     (Developer Controls → IP Allowlist);
//   - X-Payout-Idempotency is mandatory on Create Payout.
type Payouts struct {
	core
	// AccountNumber is the RazorpayX business (current/virtual) account
	// number payouts are debited from. Not a secret, but configuration.
	AccountNumber string
	WebhookSecret string
}

var _ payouts.PayoutProvider = (*Payouts)(nil)

func NewPayouts(keyID, keySecret, accountNumber, webhookSecret string, hc *http.Client) *Payouts {
	return &Payouts{core: newCore(keyID, keySecret, hc), AccountNumber: accountNumber, WebhookSecret: webhookSecret}
}

func (p *Payouts) Name() string        { return "razorpayx" }
func (p *Payouts) Environment() string { return ModeOf(p.KeyID) }

func mapPayoutErr(err error) error {
	switch {
	case err == nil:
		return nil
	case isNotFound(err):
		return fmt.Errorf("%w: %v", payouts.ErrProviderNotFound, err)
	case isClientError(err):
		return fmt.Errorf("%w: %v", payouts.ErrProviderRejected, err)
	}
	return err
}

// CreateContact: POST /v1/contacts (type "vendor": hosts are independent
// service providers, not employees).
func (p *Payouts) CreateContact(ctx context.Context, name, referenceID string) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	body := map[string]any{"name": name, "type": "vendor", "reference_id": referenceID}
	if err := p.do(ctx, http.MethodPost, "/v1/contacts", body, nil, &out); err != nil {
		return "", mapPayoutErr(err)
	}
	return out.ID, nil
}

// CreateFundAccount: POST /v1/fund_accounts.
func (p *Payouts) CreateFundAccount(ctx context.Context, contactID string, m payouts.PayoutMethodInput) (string, error) {
	body := map[string]any{"contact_id": contactID}
	switch m.Method {
	case "bank_account":
		body["account_type"] = "bank_account"
		body["bank_account"] = map[string]string{"name": m.HolderName, "ifsc": m.IFSC, "account_number": m.AccountNumber}
	case "vpa":
		body["account_type"] = "vpa"
		body["vpa"] = map[string]string{"address": m.VPA}
	default:
		return "", fmt.Errorf("%w: unknown method", payouts.ErrProviderRejected)
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := p.do(ctx, http.MethodPost, "/v1/fund_accounts", body, nil, &out); err != nil {
		return "", mapPayoutErr(err)
	}
	return out.ID, nil
}

type validationJSON struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Results struct {
		AccountStatus  *string `json:"account_status"`
		RegisteredName *string `json:"registered_name"`
	} `json:"results"`
}

func (v validationJSON) toPort() payouts.Validation {
	return payouts.Validation{ID: v.ID, Status: v.Status, AccountStatus: str(v.Results.AccountStatus), RegisteredName: str(v.Results.RegisteredName)}
}

// ValidateFundAccount: POST /v1/fund_accounts/validations (₹1 penny drop for
// bank accounts; Razorpay charges a fee per validation).
func (p *Payouts) ValidateFundAccount(ctx context.Context, fundAccountID, referenceID string) (payouts.Validation, error) {
	body := map[string]any{
		"account_number": p.AccountNumber,
		"fund_account":   map[string]string{"id": fundAccountID},
		"amount":         100,
		"currency":       "INR",
		"notes":          map[string]string{"dashuri_ref": referenceID},
	}
	var v validationJSON
	if err := p.do(ctx, http.MethodPost, "/v1/fund_accounts/validations", body, nil, &v); err != nil {
		return payouts.Validation{}, mapPayoutErr(err)
	}
	return v.toPort(), nil
}

// Validation: GET /v1/fund_accounts/validations/{id}.
func (p *Payouts) Validation(ctx context.Context, id string) (payouts.Validation, error) {
	var v validationJSON
	if err := p.do(ctx, http.MethodGet, "/v1/fund_accounts/validations/"+url.PathEscape(id), nil, nil, &v); err != nil {
		return payouts.Validation{}, mapPayoutErr(err)
	}
	return v.toPort(), nil
}

type payoutJSON struct {
	ID            string  `json:"id"`
	FundAccountID string  `json:"fund_account_id"`
	Amount        int64   `json:"amount"`
	Fees          *int64  `json:"fees"`
	Tax           *int64  `json:"tax"`
	Status        string  `json:"status"`
	UTR           *string `json:"utr"`
	ReferenceID   *string `json:"reference_id"`
	FailureReason *string `json:"failure_reason"`
	StatusDetails *struct {
		Reason      *string `json:"reason"`
		Description *string `json:"description"`
	} `json:"status_details"`
	CreatedAt int64 `json:"created_at"`
}

func (x payoutJSON) toPort() payouts.ProviderPayout {
	reason := str(x.FailureReason)
	if x.StatusDetails != nil && (x.Status != payouts.PayoutProcessed) {
		if d := str(x.StatusDetails.Description); d != "" {
			reason = d
		} else if r := str(x.StatusDetails.Reason); r != "" && reason == "" {
			reason = r
		}
	}
	return payouts.ProviderPayout{ID: x.ID, Status: x.Status, ReferenceID: str(x.ReferenceID), FundAccountID: x.FundAccountID,
		AmountPaise: x.Amount, FeesPaise: x.Fees, TaxPaise: x.Tax, UTR: str(x.UTR), FailureReason: reason, CreatedAt: unix(x.CreatedAt)}
}

var narrationRE = regexp.MustCompile(`[^A-Za-z0-9 ]`)

// Narration keeps the 30-character alphanumeric limit Razorpay enforces.
func Narration(s string) string {
	s = strings.TrimSpace(narrationRE.ReplaceAllString(s, ""))
	if len(s) > 30 {
		s = s[:30]
	}
	return s
}

// CreatePayout: POST /v1/payouts with X-Payout-Idempotency. queue_if_low_balance
// keeps the payout queued (not failed) when the business account is short.
func (p *Payouts) CreatePayout(ctx context.Context, in payouts.PayoutRequest) (payouts.ProviderPayout, error) {
	if in.IdempotencyKey == "" {
		return payouts.ProviderPayout{}, fmt.Errorf("%w: idempotency key required", payouts.ErrProviderRejected)
	}
	body := map[string]any{
		"account_number":       p.AccountNumber,
		"fund_account_id":      in.FundAccountID,
		"amount":               in.AmountPaise,
		"currency":             "INR",
		"mode":                 in.Mode,
		"purpose":              "payout",
		"queue_if_low_balance": true,
		"reference_id":         in.ReferenceID,
		"narration":            Narration(in.Narration),
	}
	if len(in.Notes) > 0 {
		body["notes"] = in.Notes
	}
	var x payoutJSON
	if err := p.do(ctx, http.MethodPost, "/v1/payouts", body, map[string]string{"X-Payout-Idempotency": in.IdempotencyKey}, &x); err != nil {
		return payouts.ProviderPayout{}, mapPayoutErr(err)
	}
	return x.toPort(), nil
}

// Payout: GET /v1/payouts/{id}.
func (p *Payouts) Payout(ctx context.Context, id string) (payouts.ProviderPayout, error) {
	var x payoutJSON
	if err := p.do(ctx, http.MethodGet, "/v1/payouts/"+url.PathEscape(id), nil, nil, &x); err != nil {
		return payouts.ProviderPayout{}, mapPayoutErr(err)
	}
	return x.toPort(), nil
}

// PayoutsByReference: GET /v1/payouts?account_number&reference_id.
func (p *Payouts) PayoutsByReference(ctx context.Context, referenceID string) ([]payouts.ProviderPayout, error) {
	q := url.Values{}
	q.Set("account_number", p.AccountNumber)
	q.Set("reference_id", referenceID)
	var c collection[payoutJSON]
	if err := p.do(ctx, http.MethodGet, "/v1/payouts?"+q.Encode(), nil, nil, &c); err != nil {
		return nil, mapPayoutErr(err)
	}
	out := make([]payouts.ProviderPayout, 0, len(c.Items))
	for _, x := range c.Items {
		out = append(out, x.toPort())
	}
	return out, nil
}

// VerifyWebhook: same scheme as Payments, with the RazorpayX webhook secret.
func (p *Payouts) VerifyWebhook(raw []byte, signature string) bool {
	return verifyHMAC(p.WebhookSecret, raw, signature)
}
