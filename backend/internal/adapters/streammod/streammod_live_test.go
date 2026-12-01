//go:build live

// Live check against a real Stream app (never runs in CI):
//
//	STREAM_LIVE_KEY=… STREAM_LIVE_SECRET=… STREAM_LIVE_IMAGE=/path/clean.jpg \
//	  go test -tags live -run TestLiveStreamAnalyze ./internal/adapters/streammod
package streammod

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"

	"dashuri/backend/internal/modules/moderation"
)

func TestLiveStreamAnalyze(t *testing.T) {
	key, secret, img := os.Getenv("STREAM_LIVE_KEY"), os.Getenv("STREAM_LIVE_SECRET"), os.Getenv("STREAM_LIVE_IMAGE")
	if key == "" || secret == "" || img == "" {
		t.Skip("set STREAM_LIVE_KEY, STREAM_LIVE_SECRET and STREAM_LIVE_IMAGE")
	}
	frame, err := os.ReadFile(img)
	if err != nil {
		t.Fatal(err)
	}
	c := New(key, secret, "", &http.Client{Timeout: 15 * time.Second})
	start := time.Now()
	s, err := c.Score(context.Background(), frame)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("score %+v explicit=%.3f flagged=%v in %s", s, s.Explicit(), s.Flagged(moderation.DefaultFlagThreshold), time.Since(start))
	if s.Flagged(moderation.DefaultFlagThreshold) {
		t.Fatal("a clean image was flagged")
	}
}
