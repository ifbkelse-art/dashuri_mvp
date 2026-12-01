// Package jobs holds scheduled, idempotent batch jobs. They run in the API
// process: Cloud Scheduler calls POST /internal/jobs/tick every minute and
// the tick runs whichever jobs are due (Runner, tick.go); the fast call/host
// sweeps also run while API traffic flows (Sweeper). `worker <job>` still
// runs one job by hand. Each area registers its jobs from its own file with
// Register in an init function. See docs/architecture/SCHEDULED_JOBS.md.
package jobs

import (
	"context"
	"sort"

	"dashuri/backend/internal/wiring"
)

// Job is one scheduled batch job. Run must be idempotent and bounded.
type Job struct {
	Name string
	// Schedule (IST): "every N min", "hourly" or "daily HH:MM". The tick
	// runner parses it (ParseSchedule); an unparsable schedule fails tests.
	Schedule string
	Doc      string
	Run      func(ctx context.Context, env wiring.Env) error
	// Once, when set, is the single short pass the tick runner uses instead
	// of Run (Run may loop for a minute when started by `worker`).
	Once func(ctx context.Context, env wiring.Env) error
	// Sweep marks the fast jobs that also run while API traffic flows
	// (at most every SweepGap): call timeouts, in-call balance, host presence.
	Sweep bool
}

// pass returns the function the in-process runner calls.
func (j Job) pass() func(context.Context, wiring.Env) error {
	if j.Once != nil {
		return j.Once
	}
	return j.Run
}

var registry = map[string]Job{}

// Register adds a job; duplicate names panic at startup.
func Register(j Job) {
	if _, dup := registry[j.Name]; dup {
		panic("jobs: duplicate job " + j.Name)
	}
	registry[j.Name] = j
}

// Get returns a registered job.
func Get(name string) (Job, bool) { j, ok := registry[name]; return j, ok }

// All returns jobs sorted by name.
func All() []Job {
	out := make([]Job, 0, len(registry))
	for _, j := range registry {
		out = append(out, j)
	}
	sort.Slice(out, func(i, k int) bool { return out[i].Name < out[k].Name })
	return out
}
