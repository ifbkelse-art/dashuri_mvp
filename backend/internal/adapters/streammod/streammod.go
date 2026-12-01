// Package streammod implements moderation.NudityClassifier with Stream's AI
// Moderation "analyze" API (founder decision, 1 Dec 2026: Stream instead of
// Sightengine; Stream's monthly free credit covers far more calls).
//
//	POST https://chat.stream-io-api.com/api/v2/moderation/analyze?api_key=…
//	Authorization: <server JWT>, Stream-Auth-Type: jwt
//	multipart: payload = JSON file part {"config_key": …}, image:frame = JPEG
//
// The policy (config_key, default "dashuri_call_frames") lives in Stream:
// ai_image_config, async false, rules "Explicit" and "Non-Explicit Nudity of
// Intimate parts and Kissing" with action flag (Stream never removes
// anything itself; Dashuri's moderation service decides).
//
// Mapping to NudityScore: the "Explicit" class (or its "Explicit Sexual
// Activity" subclass) is explicit content and drives Flagged; the
// non-explicit nudity class is recorded as Suggestive and never flags.
package streammod

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"dashuri/backend/internal/modules/moderation"
)

// DefaultBaseURL is Stream's REST host for moderation.
const DefaultBaseURL = "https://chat.stream-io-api.com/api/v2"

// retryDelay is the wait before the single retry after a 503 (a variable so
// tests run fast).
var retryDelay = 800 * time.Millisecond

// DefaultConfigKey is the Stream moderation policy for call frames.
const DefaultConfigKey = "dashuri_call_frames"

// Client is the Stream moderation adapter.
type Client struct {
	APIKey    string
	APISecret string
	ConfigKey string // default DefaultConfigKey
	BaseURL   string // default DefaultBaseURL (tests use httptest)
	HTTP      *http.Client
	Now       func() time.Time // tests
}

var _ moderation.NudityClassifier = (*Client)(nil)

// New returns a classifier, or nil without credentials (the moderation
// service then refuses frames with 503 moderation_not_configured).
func New(apiKey, apiSecret, configKey string, hc *http.Client) moderation.NudityClassifier {
	if apiKey == "" || apiSecret == "" {
		return nil
	}
	return &Client{APIKey: apiKey, APISecret: apiSecret, ConfigKey: configKey, HTTP: hc}
}

func (c *Client) serverToken() (string, error) {
	now := time.Now()
	if c.Now != nil {
		now = c.Now()
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"server": true, "iat": now.Add(-5 * time.Second).Unix(),
	}).SignedString([]byte(c.APISecret))
}

// Score sends one JPEG frame for analysis and returns its scores.
func (c *Client) Score(ctx context.Context, frame []byte) (moderation.NudityScore, error) {
	key := c.ConfigKey
	if key == "" {
		key = DefaultConfigKey
	}
	payload, err := json.Marshal(map[string]string{"config_key": key})
	if err != nil {
		return moderation.NudityScore{}, err
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	// Stream reads "payload" only as a file part.
	ph := textproto.MIMEHeader{}
	ph.Set("Content-Disposition", `form-data; name="payload"; filename="payload.json"`)
	ph.Set("Content-Type", "application/json")
	pw, err := mw.CreatePart(ph)
	if err != nil {
		return moderation.NudityScore{}, err
	}
	if _, err := pw.Write(payload); err != nil {
		return moderation.NudityScore{}, err
	}
	ih := textproto.MIMEHeader{}
	ih.Set("Content-Disposition", `form-data; name="image:frame"; filename="frame.jpg"`)
	ih.Set("Content-Type", "image/jpeg")
	iw, err := mw.CreatePart(ih)
	if err != nil {
		return moderation.NudityScore{}, err
	}
	if _, err := iw.Write(frame); err != nil {
		return moderation.NudityScore{}, err
	}
	if err := mw.Close(); err != nil {
		return moderation.NudityScore{}, err
	}

	tok, err := c.serverToken()
	if err != nil {
		return moderation.NudityScore{}, fmt.Errorf("streammod: token: %w", err)
	}
	base := c.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	endpoint := strings.TrimRight(base, "/") + "/moderation/analyze?api_key=" + url.QueryEscape(c.APIKey)
	var body []byte
	// Stream answers 503 "moderation provider temporarily unavailable, please
	// retry" now and then (seen on 1 Dec 2026): retry once.
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return moderation.NudityScore{}, ctx.Err()
			case <-time.After(retryDelay):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(buf.Bytes()))
		if err != nil {
			return moderation.NudityScore{}, err
		}
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("Authorization", tok)
		req.Header.Set("Stream-Auth-Type", "jwt")
		res, err := hc.Do(req)
		if err != nil {
			return moderation.NudityScore{}, fmt.Errorf("streammod: %w", err)
		}
		body, err = io.ReadAll(io.LimitReader(res.Body, 1<<20))
		res.Body.Close()
		if err != nil {
			return moderation.NudityScore{}, err
		}
		if res.StatusCode == http.StatusServiceUnavailable && attempt == 0 {
			continue
		}
		if res.StatusCode < 200 || res.StatusCode > 299 {
			var e struct {
				Message string `json:"message"`
			}
			_ = json.Unmarshal(body, &e)
			return moderation.NudityScore{}, fmt.Errorf("streammod: status %d: %s", res.StatusCode, e.Message)
		}
		break
	}
	return ParseResponse(body)
}

// classification is one Stream image class with its confidence.
type classification struct {
	Name               string           `json:"name"`
	Confidence         float64          `json:"confidence"`
	Subclassifications []classification `json:"subclassifications"`
}

// norm turns 0–100 confidences into 0–1 (Stream policies use 0–100).
func norm(v float64) float64 {
	if v > 1 {
		v /= 100
	}
	return min(max(v, 0), 1)
}

// ParseResponse maps an analyze response to a NudityScore. It reads every
// "classifications" list in the response (one image is sent), so it does not
// depend on where Stream nests the per-image result. A response that flags
// or removes without any classification counts as explicit (fail closed).
func ParseResponse(body []byte) (moderation.NudityScore, error) {
	var root any
	if err := json.Unmarshal(body, &root); err != nil {
		return moderation.NudityScore{}, fmt.Errorf("streammod: decode: %w", err)
	}
	score := moderation.NudityScore{Vendor: "stream"}
	found := false
	var actions []string
	var walk func(v any)
	walk = func(v any) {
		switch t := v.(type) {
		case map[string]any:
			for k, child := range t {
				if (k == "action" || k == "recommended_action") && child != nil {
					if s, ok := child.(string); ok {
						actions = append(actions, s)
					}
				}
				if k == "classifications" {
					raw, _ := json.Marshal(child)
					var cs []classification
					if json.Unmarshal(raw, &cs) == nil {
						for _, c := range cs {
							found = true
							apply(&score, c)
						}
					}
					continue
				}
				walk(child)
			}
		case []any:
			for _, child := range t {
				walk(child)
			}
		}
	}
	walk(root)
	if !found {
		for _, a := range actions {
			if a == "flag" || a == "remove" || a == "bounce" || strings.HasPrefix(a, "bounce_") {
				score.SexualDisplay = 1
				return score, nil
			}
		}
		for _, a := range actions {
			if a == "keep" {
				return score, nil
			}
		}
		return moderation.NudityScore{}, errors.New("streammod: response has no classifications or action")
	}
	return score, nil
}

func apply(s *moderation.NudityScore, c classification) {
	name := strings.ToLower(c.Name)
	conf := norm(c.Confidence)
	switch {
	case strings.HasPrefix(name, "non-explicit nudity"):
		s.Suggestive = max(s.Suggestive, conf)
	case name == "explicit":
		s.SexualDisplay = max(s.SexualDisplay, conf)
		for _, sub := range c.Subclassifications {
			if strings.Contains(strings.ToLower(sub.Name), "sexual activity") {
				s.SexualActivity = max(s.SexualActivity, norm(sub.Confidence))
			}
		}
	}
}
