package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// JobRunsRepo implements jobs.Claims on platform.job_runs.
type JobRunsRepo struct{ Pool *pgxpool.Pool }

// Claim starts a run when the last start is before notBefore. The single
// upsert is atomic, so concurrent instances cannot both claim one slot.
func (r JobRunsRepo) Claim(ctx context.Context, name string, now, notBefore time.Time) (bool, error) {
	var one int
	err := r.Pool.QueryRow(ctx, `
		insert into platform.job_runs (name, last_started_at, runs)
		values ($1, $2, 1)
		on conflict (name) do update
		   set last_started_at = excluded.last_started_at,
		       runs = platform.job_runs.runs + 1
		 where platform.job_runs.last_started_at < $3
		returning 1`, name, now, notBefore).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// Failing lists the jobs among names whose latest run failed.
func (r JobRunsRepo) Failing(ctx context.Context, names []string) ([]string, error) {
	rows, err := r.Pool.Query(ctx, `
		select name from platform.job_runs
		 where last_ok = false and name = any($1) order by name`, names)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// Finish records the outcome of the run.
func (r JobRunsRepo) Finish(ctx context.Context, name string, at time.Time, runErr error, took time.Duration) error {
	var msg *string
	if runErr != nil {
		s := runErr.Error()
		if len(s) > 500 {
			s = s[:500]
		}
		msg = &s
	}
	_, err := r.Pool.Exec(ctx, `
		update platform.job_runs
		   set last_finished_at = $2, last_ok = $3, last_error = $4,
		       last_duration_ms = $5,
		       failures = case when $3 then 0 else failures + 1 end
		 where name = $1`, name, at, runErr == nil, msg, took.Milliseconds())
	return err
}
