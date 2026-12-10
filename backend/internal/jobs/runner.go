package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"dashuri/backend/internal/wiring"
)

// Claims records job runs so each due job starts once across all API
// instances (platform.job_runs; postgres.JobRunsRepo).
type Claims interface {
	// Claim marks name as started at now if its last start is before
	// notBefore (or it never ran). False means another run already did it.
	Claim(ctx context.Context, name string, now, notBefore time.Time) (bool, error)
	// Finish records the outcome of a claimed run.
	Finish(ctx context.Context, name string, at time.Time, runErr error, took time.Duration) error
}

// FailingLister is implemented by Claims stores that can list the jobs whose
// latest run failed (postgres.JobRunsRepo). Used for the external "jobs"
// health check, which must not trust a successful tick alone.
type FailingLister interface {
	Failing(ctx context.Context, names []string) ([]string, error)
}

// Result is one job the runner looked at.
type Result struct {
	Name   string `json:"name"`
	Status string `json:"status"` // ran | failed | not_due | out_of_time
	MS     int64  `json:"ms,omitempty"`
	Error  string `json:"error,omitempty"`
}

// Runner runs due jobs inside the API process.
type Runner struct {
	Env    wiring.Env
	Claims Claims
	Jobs   []Job // default: All()
	// Budget: no job starts after it is used up (the rest stay due and run
	// on the next tick). Each job also gets at most Budget to finish.
	Budget time.Duration
}

// ErrSomeFailed is returned by Tick when at least one job failed.
var ErrSomeFailed = errors.New("jobs: some jobs failed")

// Tick runs every due job, the fast sweeps first, then the rest by name.
func (r Runner) Tick(ctx context.Context) ([]Result, error) {
	list := r.Jobs
	if list == nil {
		list = All()
	}
	list = append([]Job(nil), list...)
	sort.SliceStable(list, func(i, k int) bool { return list[i].Sweep && !list[k].Sweep })
	start := r.Env.Clock.Now()
	out := make([]Result, 0, len(list))
	var failed bool
	for _, j := range list {
		spec, err := ParseSchedule(j.Schedule)
		if err != nil {
			return out, err
		}
		if r.Budget > 0 && r.Env.Clock.Now().Sub(start) >= r.Budget {
			out = append(out, Result{Name: j.Name, Status: "out_of_time"})
			continue
		}
		res := r.runIfDue(ctx, j, spec.NotBefore(r.Env.Clock.Now()))
		failed = failed || res.Status == "failed"
		out = append(out, res)
	}
	if failed {
		return out, ErrSomeFailed
	}
	return out, nil
}

// Sweep runs the fast jobs (Job.Sweep) that did not start within gap.
func (r Runner) Sweep(ctx context.Context, gap time.Duration) []Result {
	list := r.Jobs
	if list == nil {
		list = All()
	}
	var out []Result
	for _, j := range list {
		if j.Sweep {
			out = append(out, r.runIfDue(ctx, j, r.Env.Clock.Now().Add(-gap)))
		}
	}
	return out
}

func (r Runner) runIfDue(ctx context.Context, j Job, notBefore time.Time) Result {
	now := r.Env.Clock.Now()
	ok, err := r.Claims.Claim(ctx, j.Name, now, notBefore)
	if err != nil {
		slog.ErrorContext(ctx, "job claim failed", "job", j.Name, "err", err)
		return Result{Name: j.Name, Status: "failed", Error: "claim failed"}
	}
	if !ok {
		return Result{Name: j.Name, Status: "not_due"}
	}
	jctx := ctx
	if r.Budget > 0 {
		var cancel context.CancelFunc
		jctx, cancel = context.WithTimeout(ctx, r.Budget)
		defer cancel()
	}
	runErr := runSafely(jctx, j, r.Env)
	took := r.Env.Clock.Now().Sub(now)
	if err := r.Claims.Finish(context.WithoutCancel(ctx), j.Name, r.Env.Clock.Now(), runErr, took); err != nil {
		slog.ErrorContext(ctx, "job finish not recorded", "job", j.Name, "err", err)
	}
	if runErr != nil {
		slog.ErrorContext(ctx, "job failed", "job", j.Name, "err", runErr, "duration_ms", took.Milliseconds())
		return Result{Name: j.Name, Status: "failed", MS: took.Milliseconds(), Error: runErr.Error()}
	}
	return Result{Name: j.Name, Status: "ran", MS: took.Milliseconds()}
}

// runSafely turns a panic in one job into an error so the others still run.
func runSafely(ctx context.Context, j Job, env wiring.Env) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v", p)
		}
	}()
	return j.pass()(ctx, env)
}
