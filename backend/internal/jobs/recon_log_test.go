package jobs

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"dashuri/backend/internal/platform/healthping"
	"dashuri/backend/internal/wiring"
)

// Audit P1-2: a reconciliation run with new findings logs at ERROR (the
// production error alert emails it); a run with only known open findings
// logs at INFO, so an open finding does not email every day.
func TestLogReconSeverity(t *testing.T) {
	prev := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prev) })
	for _, tc := range []struct {
		newFindings int
		want        string
	}{{1, "ERROR"}, {0, "INFO"}} {
		var buf bytes.Buffer
		slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
		logRecon("payments reconciliation", "run-1", 10, 3, tc.newFindings)
		var rec map[string]any
		if err := json.Unmarshal(buf.Bytes(), &rec); err != nil {
			t.Fatal(err)
		}
		if rec["level"] != tc.want {
			t.Errorf("new findings %d: level %v, want %s", tc.newFindings, rec["level"], tc.want)
		}
	}
}

// A reconciliation run with NEW findings turns its own external check down;
// a run with only known open findings reports up (no repeated alarm).
func TestPingRecon(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { paths = append(paths, r.URL.Path) }))
	t.Cleanup(srv.Close)
	env := wiring.Env{Health: &healthping.Pinger{Base: srv.URL, PingKey: "key", HTTP: srv.Client()}}
	pingRecon(context.Background(), env, healthping.ReconPayments, 10, 3, 2)
	pingRecon(context.Background(), env, healthping.ReconPayments, 10, 3, 0)
	want := []string{"/key/dashuri-recon-payments/fail", "/key/dashuri-recon-payments"}
	if len(paths) != 2 || paths[0] != want[0] || paths[1] != want[1] {
		t.Fatalf("pings %v, want %v", paths, want)
	}
	pingRecon(context.Background(), wiring.Env{}, healthping.ReconPayouts, 1, 0, 1) // pings off: no panic
}
