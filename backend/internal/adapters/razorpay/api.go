// Package razorpay implements Dashuri's payment and payout provider ports
// against Razorpay:
//
//   - Gateway  implements purchases.PaymentGateway (Razorpay Payments: Orders,
//     Payments, Refunds, Disputes, checkout and webhook signatures).
//   - Payouts  implements payouts.PayoutProvider (RazorpayX: Contacts, Fund
//     Accounts, Fund Account Validation, Payouts, webhook signatures).
//
// Credentials are server-held and come from environment variables backed by
// Secret Manager; nothing here logs a secret, a full account number or a
// raw webhook body.
package razorpay

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// BaseURL is Razorpay's API root for both Payments and RazorpayX. Test or
// live mode is selected by the key (rzp_test_… / rzp_live_…), not the URL.
const BaseURL = "https://api.razorpay.com"

// core is the authenticated HTTP transport shared by both clients.
type core struct {
	HTTP      *http.Client
	BaseURL   string
	KeyID     string
	KeySecret string
}

func newCore(keyID, keySecret string, hc *http.Client) core {
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	return core{HTTP: hc, BaseURL: BaseURL, KeyID: keyID, KeySecret: keySecret}
}

// ModeOf derives "test" or "live" from a key id.
func ModeOf(keyID string) string {
	if strings.HasPrefix(keyID, "rzp_live_") {
		return "live"
	}
	return "test"
}

// APIError is a non-2xx answer from Razorpay.
type APIError struct {
	Status      int
	Code        string
	Description string
	Reason      string
	Field       string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("razorpay: HTTP %d %s: %s", e.Status, e.Code, e.Description)
}

// errNotConfigured is returned when a client has no credentials.
var errNotConfigured = errors.New("razorpay: not configured")

// do sends one request. headers may add e.g. X-Payout-Idempotency.
func (c core) do(ctx context.Context, method, path string, body any, headers map[string]string, out any) error {
	if c.KeyID == "" || c.KeySecret == "" {
		return errNotConfigured
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+path, rd)
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.KeyID, c.KeySecret)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		// Network errors are transient: the caller may retry (idempotently).
		return fmt.Errorf("razorpay: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		e := &APIError{Status: resp.StatusCode}
		var env struct {
			Error struct {
				Code        string `json:"code"`
				Description string `json:"description"`
				Reason      string `json:"reason"`
				Field       string `json:"field"`
			} `json:"error"`
		}
		if json.Unmarshal(b, &env) == nil {
			e.Code, e.Description, e.Reason, e.Field = env.Error.Code, env.Error.Description, env.Error.Reason, env.Error.Field
		}
		return e
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("razorpay: decode %s %s: %w", method, path, err)
	}
	return nil
}

// isNotFound: Razorpay answers 400 BAD_REQUEST_ERROR "The id provided does
// not exist" (and sometimes 404) for unknown ids.
func isNotFound(err error) bool {
	var e *APIError
	if !errors.As(err, &e) {
		return false
	}
	if e.Status == http.StatusNotFound {
		return true
	}
	d := strings.ToLower(e.Description)
	return e.Status == http.StatusBadRequest && (strings.Contains(d, "does not exist") || strings.Contains(d, "not found"))
}

// isClientError: a 4xx other than 429 (rate limited) and 409 (concurrent
// idempotent request in flight). Retrying the same request will not help.
func isClientError(err error) bool {
	var e *APIError
	return errors.As(err, &e) && e.Status >= 400 && e.Status < 500 && e.Status != http.StatusTooManyRequests && e.Status != http.StatusConflict
}

// HMACHex is hex(HMAC-SHA256(message, secret)), Razorpay's signature scheme
// for checkout responses and webhooks.
func HMACHex(secret string, message []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(message)
	return hex.EncodeToString(m.Sum(nil))
}

// verifyHMAC compares in constant time; an empty secret or signature never verifies.
func verifyHMAC(secret string, message []byte, signature string) bool {
	if secret == "" || signature == "" {
		return false
	}
	want := HMACHex(secret, message)
	return subtle.ConstantTimeCompare([]byte(want), []byte(strings.ToLower(strings.TrimSpace(signature)))) == 1
}

func unix(ts int64) time.Time {
	if ts <= 0 {
		return time.Time{}
	}
	return time.Unix(ts, 0).UTC()
}

// notes converts Razorpay's notes (an object, or [] when empty) to a map.
func notes(raw json.RawMessage) map[string]string {
	out := map[string]string{}
	if len(raw) == 0 || raw[0] != '{' {
		return out
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return out
	}
	for k, v := range m {
		if s, ok := v.(string); ok {
			out[k] = s
		} else if v != nil {
			out[k] = fmt.Sprint(v)
		}
	}
	return out
}
