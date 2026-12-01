package streammod

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"

	"dashuri/backend/internal/modules/moderation"
)

func TestParseResponse(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		flagged  bool
		explicit float64
		wantErr  bool
	}{
		{"clean image", `{"results":{"images":[{"id":"frame","action":"keep","confidence":0.02,"classifications":[]}]}}`, false, 0, false},
		{"explicit 0-1", `{"images":{"frame":{"action":"flag","classifications":[{"name":"Explicit","confidence":0.91,"subclassifications":[{"name":"Explicit Sexual Activity","confidence":0.88}]}]}}}`, true, 0.91, false},
		{"explicit 0-100", `{"results":[{"classifications":[{"name":"Explicit","confidence":72}]}]}`, true, 0.72, false},
		{"below threshold", `{"results":[{"classifications":[{"name":"Explicit","confidence":0.4}]}]}`, false, 0.4, false},
		{"non-explicit nudity never flags", `{"results":[{"action":"flag","classifications":[{"name":"Non-Explicit Nudity of Intimate parts and Kissing","confidence":0.97}]}]}`, false, 0, false},
		{"flag without classes fails closed", `{"recommended_action":"remove"}`, true, 1, false},
		{"keep without classes", `{"recommended_action":"keep"}`, false, 0, false},
		{"nothing usable", `{"duration":"1ms"}`, false, 0, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, err := ParseResponse([]byte(c.body))
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v", err)
			}
			if err != nil {
				return
			}
			if s.Vendor != "stream" || s.Flagged(moderation.DefaultFlagThreshold) != c.flagged || s.Explicit() != c.explicit {
				t.Fatalf("score %+v flagged=%v explicit=%v", s, s.Flagged(moderation.DefaultFlagThreshold), s.Explicit())
			}
		})
	}
}

func TestScoreSendsFrameWithPolicyAndServerToken(t *testing.T) {
	var gotPayload, gotFrame string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/moderation/analyze" || r.URL.Query().Get("api_key") != "key-1" || r.Header.Get("Stream-Auth-Type") != "jwt" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		tok, err := jwt.Parse(r.Header.Get("Authorization"), func(*jwt.Token) (any, error) { return []byte("secret-1"), nil })
		if err != nil || !tok.Valid || tok.Claims.(jwt.MapClaims)["server"] != true {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mr, err := r.MultipartReader()
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		for {
			p, err := mr.NextPart()
			if err != nil {
				break
			}
			b, _ := io.ReadAll(p)
			switch p.FormName() {
			case "payload":
				if p.FileName() == "" { // Stream ignores a plain field
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				gotPayload = string(b)
			case "image:frame":
				gotFrame = string(b)
			}
		}
		_, _ = w.Write([]byte(`{"results":[{"classifications":[{"name":"Explicit","confidence":0.8}]}]}`))
	}))
	defer srv.Close()

	c, ok := New("key-1", "secret-1", "", srv.Client()).(*Client)
	if !ok {
		t.Fatal("New should build a client")
	}
	c.BaseURL = srv.URL
	s, err := c.Score(context.Background(), []byte("JPEGDATA"))
	if err != nil {
		t.Fatal(err)
	}
	var p map[string]string
	_ = json.Unmarshal([]byte(gotPayload), &p)
	if p["config_key"] != DefaultConfigKey || gotFrame != "JPEGDATA" || !s.Flagged(moderation.DefaultFlagThreshold) {
		t.Fatalf("payload=%q frame=%q score=%+v", gotPayload, gotFrame, s)
	}
}

func TestScoreReportsStreamErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"message":"moderation not configured"}`))
	}))
	defer srv.Close()
	c := &Client{APIKey: "k", APISecret: "s", BaseURL: srv.URL, HTTP: srv.Client()}
	if _, err := c.Score(context.Background(), []byte("x")); err == nil || !strings.Contains(err.Error(), "moderation not configured") {
		t.Fatalf("err = %v", err)
	}
	if New("", "s", "", nil) != nil {
		t.Fatal("no key must mean no classifier")
	}
}
