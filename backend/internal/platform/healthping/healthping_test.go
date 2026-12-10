package healthping

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type hit struct{ path, body string }

func server(t *testing.T, status int) (*httptest.Server, *[]hit) {
	var mu sync.Mutex
	var hits []hit
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		hits = append(hits, hit{r.URL.Path + "?" + r.URL.RawQuery, string(b)})
		mu.Unlock()
		w.WriteHeader(status)
	}))
	t.Cleanup(s.Close)
	return s, &hits
}

func TestPingPaths(t *testing.T) {
	s, hits := server(t, http.StatusOK)
	p := &Pinger{Base: s.URL, PingKey: "k3y", HTTP: s.Client()}
	p.Success(context.Background(), Jobs, "ok")
	p.Fail(context.Background(), ReconPayments, "2 new findings")
	want := []hit{{"/k3y/dashuri-jobs?create=0", "ok"}, {"/k3y/dashuri-recon-payments/fail?create=0", "2 new findings"}}
	if len(*hits) != 2 || (*hits)[0] != want[0] || (*hits)[1] != want[1] {
		t.Fatalf("hits %+v", *hits)
	}
}

func TestOffWithoutKey(t *testing.T) {
	if New("  ") != nil {
		t.Fatal("empty key should turn pings off")
	}
	var p *Pinger
	p.Success(context.Background(), Jobs, "") // nil-safe, no panic
}

// The ping key is a secret: a failed ping must not log it.
func TestFailureLogsNoKey(t *testing.T) {
	prev := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prev) })
	var buf bytes.Buffer
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))

	s, _ := server(t, http.StatusInternalServerError)
	(&Pinger{Base: s.URL, PingKey: "SECRETKEY", HTTP: s.Client()}).Success(context.Background(), Jobs, "")
	(&Pinger{Base: "http://127.0.0.1:1", PingKey: "SECRETKEY"}).Success(context.Background(), Jobs, "")
	out := buf.String()
	if strings.Count(out, "health ping failed") != 2 {
		t.Fatalf("want two failure logs: %s", out)
	}
	if strings.Contains(out, "SECRETKEY") {
		t.Fatalf("ping key logged: %s", out)
	}
}
