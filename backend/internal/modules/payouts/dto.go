package payouts

import (
	"strings"
	"time"
)

// Wire types for this module. Keep in sync with api/openapi/dashuri.v1.yaml.

type WithdrawalRequest struct {
	Beans int64 `json:"beans"`
}

// validate only checks shape; the minimum comes from the economy rules in the service.
func (r WithdrawalRequest) validate() map[string]string {
	errs := map[string]string{}
	if r.Beans <= 0 {
		errs["beans"] = "must_be_positive"
	}
	return errs
}

type Withdrawal struct {
	Id          string `json:"id"`
	Beans       int64  `json:"beans"`
	AmountPaise int64  `json:"amount_paise"`
	// FeePaise is the processing fee taken from AmountPaise; NetPaise is what
	// the host receives.
	FeePaise    int64      `json:"fee_paise"`
	NetPaise    int64      `json:"net_paise"`
	Status      string     `json:"status"`
	RequestedAt time.Time  `json:"requested_at"`
	PaidAt      *time.Time `json:"paid_at,omitempty"`
}

// PayoutMethodRequest: PUT /v1/host/payout-method. account_number is never
// stored or echoed back.
type PayoutMethodRequest struct {
	Method        string `json:"method"` // bank_account | vpa
	HolderName    string `json:"holder_name"`
	AccountNumber string `json:"account_number,omitempty"`
	IFSC          string `json:"ifsc,omitempty"`
	VPA           string `json:"vpa,omitempty"`
}

func (r *PayoutMethodRequest) normalize() {
	r.HolderName = strings.Join(strings.Fields(r.HolderName), " ")
	r.AccountNumber = strings.ReplaceAll(strings.TrimSpace(r.AccountNumber), " ", "")
	r.IFSC = strings.ToUpper(strings.TrimSpace(r.IFSC))
	r.VPA = strings.ToLower(strings.TrimSpace(r.VPA))
}

func (r PayoutMethodRequest) validate() map[string]string {
	errs := map[string]string{}
	if !nameRE.MatchString(r.HolderName) {
		errs["holder_name"] = "invalid"
	}
	switch r.Method {
	case "bank_account":
		if !accountRE.MatchString(r.AccountNumber) {
			errs["account_number"] = "invalid"
		}
		if !ifscRE.MatchString(r.IFSC) {
			errs["ifsc"] = "invalid"
		}
		if r.VPA != "" {
			errs["vpa"] = "not_allowed"
		}
	case "vpa":
		if !vpaRE.MatchString(r.VPA) {
			errs["vpa"] = "invalid"
		}
		if r.AccountNumber != "" || r.IFSC != "" {
			errs["account_number"] = "not_allowed"
		}
	default:
		errs["method"] = "must_be_bank_account_or_vpa"
	}
	return errs
}

// PayoutMethod is the host's masked payout method.
type PayoutMethod struct {
	Method           string    `json:"method"`
	HolderName       string    `json:"holder_name"`
	AccountLast4     *string   `json:"account_last4"`
	IFSC             *string   `json:"ifsc"`
	VPA              *string   `json:"vpa"` // masked
	ValidationStatus string    `json:"validation_status"`
	AccountStatus    *string   `json:"account_status"`
	NameReview       string    `json:"name_review"`
	Status           string    `json:"status"`
	Verified         bool      `json:"verified"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// ReviewRequest: finance approve / reject / retry / release. A note is
// required for every decision that does not pay (it is the audit reason).
type ReviewRequest struct {
	Note string `json:"note"`
}

func (r ReviewRequest) validate(required bool) map[string]string {
	errs := map[string]string{}
	if required && len(strings.TrimSpace(r.Note)) < 5 {
		errs["note"] = "required"
	}
	if len(r.Note) > 500 {
		errs["note"] = "too_long"
	}
	return errs
}

type BeneficiaryReviewRequest struct {
	Decision string `json:"decision"` // approve | reject
	Note     string `json:"note"`
}

func (r BeneficiaryReviewRequest) validate() map[string]string {
	errs := map[string]string{}
	if r.Decision != "approve" && r.Decision != "reject" {
		errs["decision"] = "must_be_approve_or_reject"
	}
	if len(strings.TrimSpace(r.Note)) < 5 {
		errs["note"] = "required"
	}
	if len(r.Note) > 500 {
		errs["note"] = "too_long"
	}
	return errs
}
