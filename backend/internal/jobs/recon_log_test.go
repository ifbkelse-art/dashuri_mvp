package jobs

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"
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
