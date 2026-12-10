package jobs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"dashuri/backend/internal/platform/clock"
	"dashuri/backend/internal/platform/healthping"
	"dashuri/backend/internal/wiring"
)

func TestEveryRegisteredScheduleParses(t *testing.T) {
	if len(All()) < 20 {
		t.Fatalf("expected the registered jobs, got %d", len(All()))
	}
	for _, j := range All() {
		if _, err := ParseSchedule(j.Schedule); err != nil {
			t.Errorf("%s: %v", j.Name, err)
		}
	}
}

func TestParseScheduleRejectsJunk(t *testing.T) {
	for _, s := range []string{"", "every min", "every 0 min", "daily 25:00", "weekly", "every 5 mins"} {
		if _, err := ParseSchedule(s); err == nil {
			t.Errorf("%q parsed", s)
		}
	}
}

func TestNotBefore(t *testing.T) {
	now := time.Date(2026, 12, 3, 22, 0, 0, 0, time.UTC) // 03:30 IST on 4 Dec
	every, _ := ParseSchedule("every 10 min")
	if got, want := every.NotBefore(now), now.Add(-10*time.Minute+tickSlack); !got.Equal(want) {
		t.Fatalf("every: %v want %v", got, want)
	}
	// 03:30 IST today has just arrived.
	d, _ := ParseSchedule("daily 03:30")
	if got, want := d.NotBefore(now), time.Date(2026, 12, 4, 3, 30, 0, 0, IST); !got.Equal(want) {
		t.Fatalf("daily at time: %v want %v", got, want)
	}
	// 04:00 IST today hasn't come yet: the anchor is yesterday's.
	d4, _ := ParseSchedule("daily 04:00")
	if got, want := d4.NotBefore(now), time.Date(2026, 12, 3, 4, 0, 0, 0, IST); !got.Equal(want) {
		t.Fatalf("daily before time: %v want %v", got, want)
	}
}

// memClaims is an in-memory platform.job_runs.
type memClaims struct {
	mu       sync.Mutex
	started  map[string]time.Time
	finished map[string]error
}

func newMem() *memClaims {
	return &memClaims{started: map[string]time.Time{}, finished: map[string]error{}}
}

func (m *memClaims) Claim(_ context.Context, name string, now, notBefore time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if last, ok := m.started[name]; ok && !last.Before(notBefore) {
		return false, nil
	}
	m.started[name] = now
	return true, nil
}

func (m *memClaims) Finish(_ context.Context, name string, _ time.Time, err error, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.finished[name] = err
	return nil
}

// Failing makes memClaims a FailingLister, like postgres.JobRunsRepo.
func (m *memClaims) Failing(_ context.Context, names []string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for _, n := range names {
		if err, ok := m.finished[n]; ok && err != nil {
			out = append(out, n)
		}
	}
	return out, nil
}

func testJobs(calls *[]string) []Job {
	rec := func(name string, err error) func(context.Context, wiring.Env) error {
		return func(context.Context, wiring.Env) error { *calls = append(*calls, name); return err }
	}
	return []Job{
		{Name: "a-daily", Schedule: "daily 03:00", Run: rec("a-daily", nil)},
		{Name: "b-fast", Schedule: "every 1 min", Run: rec("b-fast-loop", nil), Once: rec("b-fast", nil), Sweep: true},
		{Name: "c-ten", Schedule: "every 10 min", Run: rec("c-ten", nil)},
		{Name: "d-panics", Schedule: "hourly", Run: func(context.Context, wiring.Env) error { panic("boom") }},
	}
}

func TestTickRunsDueJobsOnceSweepsFirstAndSurvivesFailures(t *testing.T) {
	var calls []string
	now := time.Date(2026, 12, 3, 6, 0, 0, 0, time.UTC)
	claims := newMem()
	r := Runner{Env: wiring.Env{Clock: clock.Fixed{T: now}}, Claims: claims, Jobs: testJobs(&calls)}

	res, err := r.Tick(context.Background())
	if !errors.Is(err, ErrSomeFailed) {
		t.Fatalf("err = %v", err)
	}
	if len(calls) != 3 || calls[0] != "b-fast" {
		t.Fatalf("calls = %v (fast job first, Once not Run)", calls)
	}
	if res[len(res)-1].Status != "failed" || claims.finished["d-panics"] == nil {
		t.Fatalf("panic not reported: %+v", res)
	}

	// Same minute again: nothing is due.
	calls = nil
	if _, err := r.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 0 {
		t.Fatalf("re-ran: %v", calls)
	}

	// 1 minute later only the fast job is due; 10 minutes later c-ten too.
	r.Env.Clock = clock.Fixed{T: now.Add(time.Minute)}
	_, _ = r.Tick(context.Background())
	r.Env.Clock = clock.Fixed{T: now.Add(10 * time.Minute)}
	_, _ = r.Tick(context.Background())
	want := []string{"b-fast", "b-fast", "c-ten"}
	if len(calls) != 3 || calls[0] != want[0] || calls[1] != want[1] || calls[2] != want[2] {
		t.Fatalf("calls = %v want %v", calls, want)
	}
}

func TestSweepRunsOnlyFastJobsWithinGap(t *testing.T) {
	var calls []string
	now := time.Date(2026, 12, 3, 6, 0, 0, 0, time.UTC)
	r := Runner{Env: wiring.Env{Clock: clock.Fixed{T: now}}, Claims: newMem(), Jobs: testJobs(&calls)}
	r.Sweep(context.Background(), SweepGap)
	r.Sweep(context.Background(), SweepGap) // within the gap
	r.Env.Clock = clock.Fixed{T: now.Add(SweepGap + time.Second)}
	r.Sweep(context.Background(), SweepGap)
	if len(calls) != 2 || calls[0] != "b-fast" || calls[1] != "b-fast" {
		t.Fatalf("calls = %v", calls)
	}
}

type fakeAuth struct{ ok bool }

func (f fakeAuth) VerifyPush(context.Context, string) error {
	if f.ok {
		return nil
	}
	return errors.New("no")
}

func TestTickHandler(t *testing.T) {
	var calls []string
	now := time.Date(2026, 12, 3, 6, 0, 0, 0, time.UTC)
	jobsOK := testJobs(&calls)[:3]
	r := Runner{Env: wiring.Env{Clock: clock.Fixed{T: now}}, Claims: newMem(), Jobs: jobsOK, Budget: time.Minute}

	rec := httptest.NewRecorder()
	Handler(r, fakeAuth{}).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, TickPath, nil))
	if rec.Code != http.StatusUnauthorized || len(calls) != 0 {
		t.Fatalf("unauthenticated tick: %d %v", rec.Code, calls)
	}

	rec = httptest.NewRecorder()
	Handler(r, fakeAuth{ok: true}).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, TickPath, nil))
	if rec.Code != http.StatusOK || len(calls) != 3 {
		t.Fatalf("tick: %d %v", rec.Code, calls)
	}
	var body struct{ Jobs []Result }
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body.Jobs) != 3 {
		t.Fatalf("body %s", rec.Body.String())
	}

	r.Jobs = testJobs(&calls) // includes the panicking job
	r.Claims = newMem()
	rec = httptest.NewRecorder()
	Handler(r, fakeAuth{ok: true}).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, TickPath, nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("failed job should give 500, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	Handler(r, fakeAuth{ok: true}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, TickPath, nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET: %d", rec.Code)
	}
}

func TestBudgetStopsStartingJobs(t *testing.T) {
	var calls []string
	start := time.Date(2026, 12, 3, 6, 0, 0, 0, time.UTC)
	clk := &stepClock{t: start, step: 40 * time.Second}
	r := Runner{Env: wiring.Env{Clock: clk}, Claims: newMem(), Jobs: testJobs(&calls)[:3], Budget: time.Minute}
	res, _ := r.Tick(context.Background())
	if res[len(res)-1].Status != "out_of_time" {
		t.Fatalf("results %+v", res)
	}
}

type stepClock struct {
	t    time.Time
	step time.Duration
}

func (c *stepClock) Now() time.Time { c.t = c.t.Add(c.step); return c.t }

// Audit P1-5: every authenticated tick logs "jobs tick", even when no job was
// due, because the production "jobs tick stopped" alert counts that line. A
// rejected (unauthenticated) call does not, so it cannot hide an outage.
func TestTickHeartbeatLogged(t *testing.T) {
	prev := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prev) })
	var buf bytes.Buffer
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	var calls []string
	now := time.Date(2026, 12, 3, 6, 0, 0, 0, time.UTC)
	claims := newMem()
	r := Runner{Env: wiring.Env{Clock: clock.Fixed{T: now}}, Claims: claims, Jobs: testJobs(&calls)[:3], Budget: time.Minute}
	heartbeats := func() int { return strings.Count(buf.String(), `"msg":"jobs tick"`) }

	Handler(r, fakeAuth{}).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, TickPath, nil))
	if n := heartbeats(); n != 0 {
		t.Fatalf("rejected tick logged a heartbeat (%d)", n)
	}
	Handler(r, fakeAuth{ok: true}).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, TickPath, nil))
	ranBefore := len(calls)
	// Same minute, same claims: nothing is due now, but the tick still logs.
	Handler(r, fakeAuth{ok: true}).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, TickPath, nil))
	if len(calls) != ranBefore {
		t.Fatalf("second tick re-ran jobs: %v", calls)
	}
	if n := heartbeats(); n != 2 {
		t.Fatalf("heartbeats %d, want 2 (one per authenticated tick)", n)
	}
}

// External health checks (Healthchecks.io): the scheduler heartbeat is
// reported apart from the jobs' own health, and a failing job turns only the
// jobs check down, naming the job and nothing else.
func TestTickReportsSchedulerAndJobsSeparately(t *testing.T) {
	var mu sync.Mutex
	pings := map[string]string{} // path -> body
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		pings[r.URL.Path] = string(b)
		mu.Unlock()
	}))
	t.Cleanup(srv.Close)
	pinger := &healthping.Pinger{Base: srv.URL, PingKey: "key", HTTP: srv.Client()}
	now := time.Date(2026, 12, 3, 6, 0, 0, 0, time.UTC)
	var calls []string

	// One job panics: the tick itself still reached the API.
	r := Runner{Env: wiring.Env{Clock: clock.Fixed{T: now}, Health: pinger}, Claims: newMem(), Jobs: testJobs(&calls), Budget: time.Minute}
	Handler(r, fakeAuth{ok: true}).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, TickPath, nil))
	if _, ok := pings["/key/dashuri-scheduler-tick"]; !ok {
		t.Fatalf("no scheduler heartbeat: %v", pings)
	}
	if body, ok := pings["/key/dashuri-jobs/fail"]; !ok || body != "failing jobs (latest run): d-panics" {
		t.Fatalf("jobs check not failed with the job name: %v", pings)
	}
	if _, ok := pings["/key/dashuri-jobs"]; ok {
		t.Fatal("jobs check reported up while a job is failing")
	}

	// All jobs pass: the jobs check is up.
	clear(pings)
	r.Jobs, r.Claims = testJobs(&calls)[:3], newMem()
	Handler(r, fakeAuth{ok: true}).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, TickPath, nil))
	if _, ok := pings["/key/dashuri-jobs"]; !ok {
		t.Fatalf("jobs check not reported up: %v", pings)
	}
	if _, ok := pings["/key/dashuri-jobs/fail"]; ok {
		t.Fatal("jobs check failed with no failing job")
	}

	// A rejected (unauthenticated) call pings nothing.
	clear(pings)
	Handler(r, fakeAuth{}).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, TickPath, nil))
	if len(pings) != 0 {
		t.Fatalf("rejected tick pinged: %v", pings)
	}
}
