package purchases

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// Google Play user choice billing (India).
//
// When the user picks the alternative billing system in Google Play's choice
// screen, the app receives an externalTransactionToken. The Razorpay order
// carries it; after the payment is captured and Diamonds are credited, the
// transaction MUST be reported to Google Play within 24 hours with
// externalTransactions.create, and refunds with externalTransactions.refund.
// Docs: https://developer.android.com/google/play/billing/alternative/backend

// PlayExternalTransactions is the boundary to the Google Play Developer API
// externalTransactions resource (adapter: internal/adapters/googleplay).
type PlayExternalTransactions interface {
	CreateExternalTransaction(ctx context.Context, packageName, externalTransactionID string, body ExternalTransactionBody) (ExternalTransactionResult, error)
	GetExternalTransaction(ctx context.Context, packageName, externalTransactionID string) (ExternalTransactionResult, error)
	RefundExternalTransaction(ctx context.Context, packageName, externalTransactionID string, body ExternalRefundBody) (ExternalTransactionResult, error)
}

// Errors from the externalTransactions API.
var (
	// ErrExternalTxExists: Google already has a transaction with this id
	// (a retried report whose first response was lost).
	ErrExternalTxExists = errors.New("googleplay: external transaction already exists")
	// ErrExternalTxNotFound: no transaction with this id.
	ErrExternalTxNotFound = errors.New("googleplay: external transaction not found")
	// ErrExternalTxRejected: Google refused the request (4xx); retrying the
	// same body will fail the same way, so a person must look.
	ErrExternalTxRejected = errors.New("googleplay: external transaction rejected")
)

// Price is Google's money object: priceMicros is a decimal string.
type Price struct {
	PriceMicros string `json:"priceMicros"`
	Currency    string `json:"currency"`
}

type ExternalTransactionAddress struct {
	RegionCode         string `json:"regionCode"`
	AdministrativeArea string `json:"administrativeArea,omitempty"`
}

type OneTimeExternalTransaction struct {
	ExternalTransactionToken string `json:"externalTransactionToken"`
}

// ExternalTransactionBody is the request of externalTransactions.create for a
// one-time (consumable) purchase.
type ExternalTransactionBody struct {
	OriginalPreTaxAmount Price                       `json:"originalPreTaxAmount"`
	OriginalTaxAmount    Price                       `json:"originalTaxAmount"`
	TransactionTime      string                      `json:"transactionTime"`
	OneTimeTransaction   *OneTimeExternalTransaction `json:"oneTimeTransaction"`
	UserTaxAddress       ExternalTransactionAddress  `json:"userTaxAddress"`
}

type PartialRefund struct {
	RefundID           string `json:"refundId"`
	RefundPreTaxAmount Price  `json:"refundPreTaxAmount"`
}

// ExternalRefundBody is the request of externalTransactions.refund: exactly
// one of FullRefund / PartialRefund.
type ExternalRefundBody struct {
	RefundTime    string         `json:"refundTime"`
	FullRefund    *struct{}      `json:"fullRefund,omitempty"`
	PartialRefund *PartialRefund `json:"partialRefund,omitempty"`
}

type ExternalTransactionResult struct {
	TransactionState string // TRANSACTION_REPORTED | TRANSACTION_CANCELED
	TestPurchase     bool
	Raw              json.RawMessage // Google's response, stored for audit
}

// IndiaAdministrativeAreas are the values Google accepts for
// userTaxAddress.administrativeArea in India (externalTransactions API
// reference, read 30 Nov 2026).
var IndiaAdministrativeAreas = []string{
	"ANDAMAN AND NICOBAR ISLANDS", "ANDHRA PRADESH", "ARUNACHAL PRADESH", "ASSAM", "BIHAR", "CHANDIGARH",
	"CHHATTISGARH", "DADRA AND NAGAR HAVELI", "DADRA AND NAGAR HAVELI AND DAMAN AND DIU", "DAMAN AND DIU",
	"DELHI", "GOA", "GUJARAT", "HARYANA", "HIMACHAL PRADESH", "JAMMU AND KASHMIR", "JHARKHAND", "KARNATAKA",
	"KERALA", "LADAKH", "LAKSHADWEEP", "MADHYA PRADESH", "MAHARASHTRA", "MANIPUR", "MEGHALAYA", "MIZORAM",
	"NAGALAND", "ODISHA", "PUDUCHERRY", "PUNJAB", "RAJASTHAN", "SIKKIM", "TAMIL NADU", "TELANGANA", "TRIPURA",
	"UTTAR PRADESH", "UTTARAKHAND", "WEST BENGAL",
}

func validAdministrativeArea(s string) bool {
	for _, a := range IndiaAdministrativeAreas {
		if a == s {
			return true
		}
	}
	return false
}

// Report statuses (commerce.play_alt_billing_reports.status).
const (
	ReportPending  = "pending"
	ReportReported = "reported"
	ReportRetrying = "retrying"
	ReportFailed   = "failed" // Google rejected it; needs a person
)

// AltBillingReport is one queued report to Google Play.
type AltBillingReport struct {
	ID                    string
	OrderID               string
	Kind                  string // transaction | refund
	RefundID              string
	ExternalTransactionID string
	Status                string
	Request               json.RawMessage
	DueAt                 time.Time
	Attempts              int
	NextAttemptAt         time.Time
}

// AltBillingRepository persists the reporting queue
// (commerce.play_alt_billing_reports).
type AltBillingRepository interface {
	// EnqueueAltBillingReport inserts a report once (unique per order, kind
	// and refund id); a second call is a no-op.
	EnqueueAltBillingReport(ctx context.Context, r AltBillingReport) error
	// ClaimDueAltBillingReport locks and returns one report that is due
	// (pending/retrying, next_attempt_at ≤ now), or found=false.
	ClaimDueAltBillingReport(ctx context.Context, now time.Time, claim func(AltBillingReport) AltBillingOutcome) (found bool, err error)
	AltBillingReport(ctx context.Context, id string) (AltBillingReport, bool, error)
	// RetryAltBillingReport moves a failed report back to retrying now
	// (ErrReportNotFailed otherwise), audited in the same transaction.
	RetryAltBillingReport(ctx context.Context, id, staffID, note string) error
	// AltTransactionReported: the order's transaction report reached Google.
	AltTransactionReported(ctx context.Context, orderID string) (bool, error)
	// MissingAltTransactionReports lists credited user-choice orders in the
	// window that have no transaction report (reconciliation repairs them).
	MissingAltTransactionReports(ctx context.Context, from, to time.Time) ([]string, error)
}

// AltBillingOutcome is what one reporting attempt produced; the repository
// stores it in the same transaction that held the row lock.
type AltBillingOutcome struct {
	Status           string
	HTTPError        string
	Response         json.RawMessage
	TransactionState string
	NextAttemptAt    time.Time
}
