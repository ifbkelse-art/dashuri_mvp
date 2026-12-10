package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"dashuri/backend/internal/platform/healthping"
)

// TickPath is called by Cloud Scheduler (OIDC token) once a minute.
const TickPath = "/internal/jobs/tick"

// SweepGap is the shortest time between two request-driven sweeps (shared by
// all instances through platform.job_runs). The app polls a live call every
// 5 s, so during calls the sweeps run about this often.
const SweepGap = 5 * time.Second

// TickBudget keeps a tick well inside the Cloud Run request timeout.
const TickBudget = 2 * time.Minute

// PushAuth verifies the Google-signed OIDC token on the tick request
// (googleplay.PushVerifier).
type PushAuth interface {
	VerifyPush(ctx context.Context, authorization string) error
}

// Handler serves POST /internal/jobs/tick: runs the due jobs and reports
// what ran. 200 when all ran (or were not due), 500 when a job failed so the
// Cloud Scheduler console shows it; the next tick retries.
func Handler(r Runner, auth PushAuth) http.Handler {
	var mu sync.Mutex // one tick at a time per instance
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if err := auth.VerifyPush(req.Context(), req.Header.Get("Authorization")); err != nil {
			slog.WarnContext(req.Context(), "jobs tick rejected", "err", err)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if !mu.TryLock() {
			w.WriteHeader(http.StatusConflict)
			return
		}
		defer mu.Unlock()
		// The server's 30 s write timeout is too short for a tick.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(r.Budget + time.Minute))
		results, err := r.Tick(req.Context())
		status := http.StatusOK
		if err != nil {
			status = http.StatusInternalServerError
			if !errors.Is(err, ErrSomeFailed) {
				slog.ErrorContext(req.Context(), "jobs tick", "err", err)
			}
		}
		ran := 0
		for _, res := range results {
			if res.Status == "ran" || res.Status == "failed" {
				ran++
			}
		}
		// Logged on every tick, even when nothing was due: the production
		// alert "Dashuri jobs tick stopped" fires when this line is absent
		// (scripts/prod-alerts-setup.sh; audit P1-5).
		slog.InfoContext(req.Context(), "jobs tick", "ran", ran, "status", status)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"jobs": results})
		reportHealth(req.Context(), r, ran)
	})
}

// reportHealth sends the external (Healthchecks.io) pings after a tick:
// the scheduler heartbeat, and separately whether every job's LATEST run
// succeeded. A successful tick is not proof that all jobs pass: a daily job
// that failed at 03:00 stays failing until its next good run. Bodies carry
// job names and counts only.
func reportHealth(ctx context.Context, r Runner, ran int) {
	h := r.Env.Health
	if h == nil {
		return
	}
	h.Success(ctx, healthping.SchedulerTick, fmt.Sprintf("tick ok, %d jobs ran", ran))
	lister, ok := r.Claims.(FailingLister)
	if !ok {
		return
	}
	list := r.Jobs
	if list == nil {
		list = All()
	}
	names := make([]string, 0, len(list))
	for _, j := range list {
		names = append(names, j.Name)
	}
	failing, err := lister.Failing(ctx, names)
	if err != nil {
		// No ping: the check goes late, then down, if this persists.
		slog.WarnContext(ctx, "jobs health: listing failing jobs failed", "err", err)
		return
	}
	if len(failing) > 0 {
		h.Fail(ctx, healthping.Jobs, "failing jobs (latest run): "+strings.Join(failing, ", "))
		return
	}
	h.Success(ctx, healthping.Jobs, fmt.Sprintf("all %d jobs: latest run ok", len(names)))
}

// Sweeper wraps the API: on API traffic it starts the fast sweeps in the
// background, at most once per SweepGap per instance (the shared claim makes
// it once per SweepGap overall). Health checks and the tick itself don't
// trigger it.
func Sweeper(next http.Handler, r Runner) http.Handler {
	var last atomic.Int64 // unix nanos of the last start on this instance
	var running atomic.Bool
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasPrefix(req.URL.Path, "/v1/") {
			now := time.Now().UnixNano()
			if now-last.Load() >= int64(SweepGap) && running.CompareAndSwap(false, true) {
				last.Store(now)
				go func() {
					defer running.Store(false)
					ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
					defer cancel()
					r.Sweep(ctx, SweepGap)
				}()
			}
		}
		next.ServeHTTP(w, req)
	})
}
