//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dashuri/backend/internal/adapters/postgres"
	"dashuri/backend/internal/testsupport/pgtest"
)

func TestJobRunsClaimOnceAcrossInstances(t *testing.T) {
	api, admin := pgtest.Pools(t)
	ctx := context.Background()
	repo := postgres.JobRunsRepo{Pool: api}
	name := "test-job-" + pgtest.UUID()[:8]
	now := time.Now().UTC().Truncate(time.Millisecond)

	// 20 instances tick at once: exactly one claims the run.
	var won atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := repo.Claim(ctx, name, now, now.Add(-time.Minute))
			if err != nil {
				t.Error(err)
			}
			if ok {
				won.Add(1)
			}
		}()
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Fatalf("claims won = %d, want 1", won.Load())
	}
	if err := repo.Finish(ctx, name, now.Add(time.Second), errors.New("boom"), 1200*time.Millisecond); err != nil {
		t.Fatal(err)
	}

	// Not due yet (last start is not before notBefore).
	if ok, _ := repo.Claim(ctx, name, now.Add(30*time.Second), now); ok {
		t.Fatal("claimed before due")
	}
	// Due again a minute later; success resets the failure count.
	later := now.Add(time.Minute)
	if ok, err := repo.Claim(ctx, name, later, later.Add(-45*time.Second)); err != nil || !ok {
		t.Fatalf("due claim: %v %v", ok, err)
	}
	if err := repo.Finish(ctx, name, later, nil, time.Second); err != nil {
		t.Fatal(err)
	}
	var runs int64
	var failures int
	var ok bool
	var lastErr *string
	if err := admin.QueryRow(ctx, `select runs, failures, last_ok, last_error from platform.job_runs where name = $1`, name).
		Scan(&runs, &failures, &ok, &lastErr); err != nil {
		t.Fatal(err)
	}
	if runs != 2 || failures != 0 || !ok || lastErr != nil {
		t.Fatalf("runs=%d failures=%d ok=%v err=%v", runs, failures, ok, lastErr)
	}
}

// Failing lists only the named jobs whose latest run failed: a later good
// run clears it, and jobs outside the list (retired names) are ignored.
func TestJobRunsFailing(t *testing.T) {
	api, _ := pgtest.Pools(t)
	ctx := context.Background()
	repo := postgres.JobRunsRepo{Pool: api}
	suffix := pgtest.UUID()[:8]
	good, bad, retired := "ok-"+suffix, "bad-"+suffix, "old-"+suffix
	now := time.Now().UTC()
	for _, n := range []string{good, bad, retired} {
		if _, err := repo.Claim(ctx, n, now, now.Add(-time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	_ = repo.Finish(ctx, good, now, nil, time.Second)
	_ = repo.Finish(ctx, bad, now, errors.New("boom"), time.Second)
	_ = repo.Finish(ctx, retired, now, errors.New("boom"), time.Second)
	got, err := repo.Failing(ctx, []string{good, bad})
	if err != nil || len(got) != 1 || got[0] != bad {
		t.Fatalf("failing %v %v", got, err)
	}
	later := now.Add(2 * time.Minute)
	if _, err := repo.Claim(ctx, bad, later, later.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	_ = repo.Finish(ctx, bad, later, nil, time.Second)
	if got, err := repo.Failing(ctx, []string{good, bad}); err != nil || len(got) != 0 {
		t.Fatalf("after a good run: %v %v", got, err)
	}
}
