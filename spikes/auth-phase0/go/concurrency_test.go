package authphase0

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// Founder item 4 (2 Dec): legitimate retries must never kill a session;
// real reuse still must.

type refreshOutcome struct {
	tokens   map[string]int
	reused   int
	revoked  int
	other    []error
}

func refreshParallel(t *testing.T, s Store, token, device string, n int, at time.Time) refreshOutcome {
	t.Helper()
	out := refreshOutcome{tokens: map[string]int{}}
	var mu sync.Mutex
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			iss, err := s.Refresh(context.Background(), token, device, at, false)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				out.tokens[iss.RefreshToken]++
			case errors.Is(err, ErrRefreshReused):
				out.reused++
			case errors.Is(err, ErrSessionRevoked):
				out.revoked++
			default:
				out.other = append(out.other, err)
			}
		}()
	}
	close(start)
	wg.Wait()
	return out
}

func mustActive(t *testing.T, s Store, sid string, at time.Time, want bool) {
	t.Helper()
	ok, err := s.SessionActive(context.Background(), sid, at)
	if err != nil {
		t.Fatal(err)
	}
	if ok != want {
		t.Fatalf("session active=%v, want %v", ok, want)
	}
}

func TestC01_TwoSimultaneousRefreshes(t *testing.T) {
	s := store(t)
	iss := newSession(t, s, existingUser, t0)
	o := refreshParallel(t, s, iss.RefreshToken, "dev-test", 2, t0.Add(time.Minute))
	if len(o.tokens) != 1 || o.reused+o.revoked != 0 || len(o.other) != 0 {
		t.Fatalf("2 parallel: %+v, want both to receive the same new token", o)
	}
	mustActive(t, s, iss.SessionID, t0.Add(time.Minute), true)
}

func TestC02_TwentySimultaneousRefreshes(t *testing.T) {
	s := store(t)
	iss := newSession(t, s, existingUser, t0)
	o := refreshParallel(t, s, iss.RefreshToken, "dev-test", 20, t0.Add(time.Minute))
	if len(o.tokens) != 1 || o.reused+o.revoked != 0 || len(o.other) != 0 {
		t.Fatalf("20 parallel: tokens=%d reused=%d revoked=%d other=%v", len(o.tokens), o.reused, o.revoked, o.other)
	}
	for tok, n := range o.tokens {
		t.Logf("20 parallel refreshes → 1 new token handed to all %d; session alive", n)
		// And that token works for the next rotation.
		if _, err := s.Refresh(context.Background(), tok, "dev-test", t0.Add(2*time.Minute), false); err != nil {
			t.Fatalf("token from the parallel burst unusable: %v", err)
		}
	}
}

func TestC03_LostResponseThenRetry(t *testing.T) {
	s := store(t)
	ctx := context.Background()
	iss := newSession(t, s, existingUser, t0)
	first, err := s.Refresh(ctx, iss.RefreshToken, "dev-test", t0.Add(time.Minute), false)
	if err != nil {
		t.Fatal(err)
	}
	// Response never reached the phone; it retries 4 s later with the old token.
	retry, err := s.Refresh(ctx, iss.RefreshToken, "dev-test", t0.Add(time.Minute+4*time.Second), false)
	if err != nil {
		t.Fatalf("retry after lost response killed the session: %v", err)
	}
	if retry.RefreshToken != first.RefreshToken {
		t.Fatal("retry got a different token (would orphan the first)")
	}
	mustActive(t, s, iss.SessionID, t0.Add(2*time.Minute), true)
}

func TestC04_DuplicateRequests(t *testing.T) {
	s := store(t)
	ctx := context.Background()
	iss := newSession(t, s, existingUser, t0)
	var got []string
	for i := 0; i < 5; i++ { // the same request delivered 5 times, 1 s apart
		r, err := s.Refresh(ctx, iss.RefreshToken, "dev-test", t0.Add(time.Minute+time.Duration(i)*time.Second), false)
		if err != nil {
			t.Fatalf("duplicate %d: %v", i, err)
		}
		got = append(got, r.RefreshToken)
	}
	for _, g := range got[1:] {
		if g != got[0] {
			t.Fatal("duplicates received different tokens")
		}
	}
}

func TestC05_DelayedDuplicateAfterChildAlreadyRotated(t *testing.T) {
	s := store(t)
	ctx := context.Background()
	iss := newSession(t, s, existingUser, t0)
	at := t0.Add(time.Minute)
	child, err := s.Refresh(ctx, iss.RefreshToken, "dev-test", at, false)
	if err != nil {
		t.Fatal(err)
	}
	grand, err := s.Refresh(ctx, child.RefreshToken, "dev-test", at.Add(2*time.Second), false)
	if err != nil {
		t.Fatal(err)
	}
	// A slow duplicate of the FIRST request arrives 5 s after it.
	late, err := s.Refresh(ctx, iss.RefreshToken, "dev-test", at.Add(5*time.Second), false)
	if err != nil {
		t.Fatalf("delayed duplicate killed the session: %v", err)
	}
	if late.RefreshToken != grand.RefreshToken {
		t.Fatal("delayed duplicate should receive the session's newest token")
	}
	mustActive(t, s, iss.SessionID, at.Add(6*time.Second), true)
}

func TestC06_RetryOutsideGraceWindowIsReuse(t *testing.T) {
	s := store(t)
	ctx := context.Background()
	iss := newSession(t, s, existingUser, t0)
	at := t0.Add(time.Minute)
	if _, err := s.Refresh(ctx, iss.RefreshToken, "dev-test", at, false); err != nil {
		t.Fatal(err)
	}
	_, err := s.Refresh(ctx, iss.RefreshToken, "dev-test", at.Add(RefreshGrace+time.Second), false)
	if !errors.Is(err, ErrRefreshReused) {
		t.Fatalf("retry 11 s later: %v, want refresh_reused", err)
	}
	mustActive(t, s, iss.SessionID, at.Add(12*time.Second), false)
}

func TestC07_CrossDeviceReuseWithinGrace(t *testing.T) {
	s := store(t)
	ctx := context.Background()
	iss := newSession(t, s, existingUser, t0)
	at := t0.Add(time.Minute)
	if _, err := s.Refresh(ctx, iss.RefreshToken, "dev-test", at, false); err != nil {
		t.Fatal(err)
	}
	_, err := s.Refresh(ctx, iss.RefreshToken, "attacker-phone", at.Add(2*time.Second), false)
	if !errors.Is(err, ErrRefreshReused) {
		t.Fatalf("other device within grace: %v, want refresh_reused", err)
	}
	mustActive(t, s, iss.SessionID, at.Add(3*time.Second), false)
}

func TestC08_CrossDeviceUnusedTokenIsTheft(t *testing.T) {
	s := store(t)
	iss := newSession(t, s, existingUser, t0)
	_, err := s.Refresh(context.Background(), iss.RefreshToken, "attacker-phone", t0.Add(time.Minute), false)
	if !errors.Is(err, ErrRefreshReused) {
		t.Fatalf("stolen unused token from another device: %v, want refresh_reused", err)
	}
	mustActive(t, s, iss.SessionID, t0.Add(time.Minute), false)
}

func TestC09_RevokedSessionRefresh(t *testing.T) {
	s := store(t)
	ctx := context.Background()
	iss := newSession(t, s, existingUser, t0)
	if err := s.Revoke(ctx, iss.SessionID, "user_revoked", t0.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	o := refreshParallel(t, s, iss.RefreshToken, "dev-test", 5, t0.Add(time.Minute))
	if o.revoked != 5 || len(o.tokens) != 0 {
		t.Fatalf("revoked session: %+v, want 5× session_revoked", o)
	}
}

func TestC10_ParallelBurstAfterGraceStillSafe(t *testing.T) {
	// 20 parallel duplicates of an old token 30 s after rotation: theft
	// signal, session revoked, nobody gets a token.
	s := store(t)
	ctx := context.Background()
	iss := newSession(t, s, existingUser, t0)
	if _, err := s.Refresh(ctx, iss.RefreshToken, "dev-test", t0.Add(time.Minute), false); err != nil {
		t.Fatal(err)
	}
	o := refreshParallel(t, s, iss.RefreshToken, "dev-test", 20, t0.Add(time.Minute+30*time.Second))
	if len(o.tokens) != 0 || o.reused+o.revoked != 20 {
		t.Fatalf("late burst: %+v", o)
	}
}
