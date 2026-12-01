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
