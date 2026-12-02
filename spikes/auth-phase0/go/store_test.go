package authphase0

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// Local spike stack only: `supabase start` in spikes/auth-phase0 (port 57322)
// and `redis-server --port 56379`.
const (
	pgURL    = "postgres://postgres:postgres@127.0.0.1:57322/postgres"
	redisURL = "127.0.0.1:56379"
)

var (
	t0           = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	existingUser = "11111111-1111-4111-8111-111111111111" // an existing (Supabase-era) UUID
)

func pool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(pgURL)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 40
	p, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

var schemaOnce sync.Once

func store(t *testing.T) Store {
	t.Helper()
	p := pool(t)
	schemaOnce.Do(func() {
		b, err := os.ReadFile("schema.sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.Exec(context.Background(), string(b)); err != nil {
			t.Fatal(err)
		}
	})
	k := make([]byte, 32)
	_, _ = rand.Read(k)
	return Store{DB: p, Key: k}
}

func rdb(t *testing.T) *redis.Client {
	t.Helper()
	r := redis.NewClient(&redis.Options{Addr: redisURL})
	if err := r.Ping(context.Background()).Err(); err != nil {
		t.Fatalf("local redis-server not running on %s: %v", redisURL, err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func newSession(t *testing.T, s Store, user string, now time.Time) Issued {
	t.Helper()
	ctx := context.Background()
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	iss, err := s.CreateSession(ctx, tx, user, "dev-test", now)
	if err != nil {
		_ = tx.Rollback(ctx)
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return iss
}

// --------------------------------------------------------------- rate limits

func hitConcurrently(t *testing.T, rs RateStore, key string, n, limit int) int {
	t.Helper()
	var mu sync.Mutex
	allowed := 0
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, _, err := rs.Hit(context.Background(), key, 10*time.Minute, limit, t0)
			if err != nil {
				t.Error(err)
				return
			}
			if ok {
				mu.Lock()
				allowed++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return allowed
}

func TestP01_PostgresRateLimitExactUnderConcurrency(t *testing.T) {
	s := store(t)
	key := fmt.Sprintf("otp:ip:%d", time.Now().UnixNano())
	if got := hitConcurrently(t, PGRate{s.DB}, key, 200, 10); got != 10 {
		t.Fatalf("allowed %d of 200, want exactly 10", got)
	}
}

func TestP02_RedisRateLimitExactUnderConcurrency(t *testing.T) {
	key := fmt.Sprintf("otp:ip:%d", time.Now().UnixNano())
	if got := hitConcurrently(t, RedisRate{rdb(t)}, key, 200, 10); got != 10 {
		t.Fatalf("allowed %d of 200, want exactly 10", got)
	}
}

func TestP03_RateWindowsAreIndependent(t *testing.T) {
	for name, rs := range map[string]RateStore{"postgres": PGRate{store(t).DB}, "redis": RedisRate{rdb(t)}} {
		key := fmt.Sprintf("win:%s:%d", name, time.Now().UnixNano())
		for i := 0; i < 3; i++ {
			_, _, _ = rs.Hit(context.Background(), key, time.Minute, 3, t0)
		}
		if ok, _, _ := rs.Hit(context.Background(), key, time.Minute, 3, t0); ok {
			t.Fatalf("%s: 4th hit in window allowed", name)
		}
		if ok, _, _ := rs.Hit(context.Background(), key, time.Minute, 3, t0.Add(time.Minute)); !ok {
			t.Fatalf("%s: next window still blocked", name)
		}
	}
}

func TestP04_RedisOnceClaimExactlyOnce(t *testing.T) {
	o := RedisOnce{rdb(t)}
	key := fmt.Sprintf("fbtoken:%d", time.Now().UnixNano())
	var wins int
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := o.Claim(context.Background(), key, time.Hour)
			if err != nil {
				t.Error(err)
			}
			if ok {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("%d claims won, want 1", wins)
	}
}

// ------------------------------------------------------------------ rotation

func TestP05_RotationChain(t *testing.T) {
	s := store(t)
	iss := newSession(t, s, existingUser, t0)
	tok := iss.RefreshToken
	for i := 1; i <= 5; i++ {
		next, err := s.Refresh(context.Background(), tok, "dev-test", t0.Add(time.Duration(i)*time.Hour), false)
		if err != nil {
			t.Fatalf("rotation %d: %v", i, err)
		}
		if next.SessionID != iss.SessionID || next.RefreshToken == tok {
			t.Fatalf("rotation %d: same session, new token expected", i)
		}
		tok = next.RefreshToken
	}
}

func TestP06_ReuseRevokesWholeSession(t *testing.T) {
	s := store(t)
	ctx := context.Background()
	iss := newSession(t, s, existingUser, t0)
	next, err := s.Refresh(ctx, iss.RefreshToken, "dev-test", t0.Add(time.Minute), false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Refresh(ctx, iss.RefreshToken, "dev-test", t0.Add(2*time.Minute), false); !errors.Is(err, ErrRefreshReused) {
		t.Fatalf("old token: %v, want refresh_reused", err)
	}
	if _, err := s.Refresh(ctx, next.RefreshToken, "dev-test", t0.Add(3*time.Minute), false); !errors.Is(err, ErrSessionRevoked) {
		t.Fatalf("legit newer token after theft signal: %v, want session_revoked", err)
	}
	if ok, _ := s.SessionActive(ctx, iss.SessionID, t0.Add(3*time.Minute)); ok {
		t.Fatal("session still active after reuse")
	}
}

func TestP08_RefreshCannotExceedAbsoluteExpiry(t *testing.T) {
	s := store(t)
	ctx := context.Background()
	iss := newSession(t, s, existingUser, t0)
	tok := iss.RefreshToken
	// Active user: refresh every 20 days (always within the 30-day idle window).
	for d := 20; d < 60; d += 20 {
		next, err := s.Refresh(ctx, tok, "dev-test", t0.Add(time.Duration(d)*24*time.Hour), false)
		if err != nil {
			t.Fatalf("day %d: %v", d, err)
		}
		tok = next.RefreshToken
	}
	var exp time.Time
	if err := s.DB.QueryRow(ctx, `select expires_at from auth_spike.refresh_tokens where token_hash = $1`, hash(tok)).Scan(&exp); err != nil {
		t.Fatal(err)
	}
	if exp.After(t0.Add(AbsoluteSession)) {
		t.Fatalf("token expires %v, after the absolute cap %v", exp, t0.Add(AbsoluteSession))
	}
	if _, err := s.Refresh(ctx, tok, "dev-test", t0.Add(AbsoluteSession), false); !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("refresh at day 60: %v, want session_expired", err)
	}
}

func TestP09_IdleExpiry(t *testing.T) {
	s := store(t)
	iss := newSession(t, s, existingUser, t0)
	if _, err := s.Refresh(context.Background(), iss.RefreshToken, "dev-test", t0.Add(IdleSession+time.Second), false); !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("refresh after 30 idle days: %v, want session_expired", err)
	}
}

func TestP10_RotationRollsBackOnFailure(t *testing.T) {
	s := store(t)
	iss := newSession(t, s, existingUser, t0)
	if _, err := s.Refresh(context.Background(), iss.RefreshToken, "dev-test", t0.Add(time.Minute), true); err == nil {
		t.Fatal("injected failure not reported")
	}
	if _, err := s.Refresh(context.Background(), iss.RefreshToken, "dev-test", t0.Add(2*time.Minute), false); err != nil {
		t.Fatalf("token was consumed by a rolled-back transaction: %v", err)
	}
}

func TestP11_RevokeOneDeviceAndAll(t *testing.T) {
	s := store(t)
	ctx := context.Background()
	user := "77777777-7777-4777-8777-777777777777"
	phone := newSession(t, s, user, t0)
	tablet := newSession(t, s, user, t0.Add(time.Second))
	if err := s.Revoke(ctx, phone.SessionID, "user_revoked", t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.SessionActive(ctx, phone.SessionID, t0.Add(time.Minute)); ok {
		t.Fatal("revoked device still active")
	}
	if ok, _ := s.SessionActive(ctx, tablet.SessionID, t0.Add(time.Minute)); !ok {
		t.Fatal("other device was revoked too")
	}
	if _, err := s.Refresh(ctx, phone.RefreshToken, "dev-test", t0.Add(2*time.Minute), false); !errors.Is(err, ErrSessionRevoked) {
		t.Fatalf("refresh on revoked device: %v", err)
	}
	n, err := s.RevokeAll(ctx, user, "suspended", t0.Add(3*time.Minute))
	if err != nil || n != 1 {
		t.Fatalf("revoke all: n=%d err=%v, want 1 remaining session revoked", n, err)
	}
	if ok, _ := s.SessionActive(ctx, tablet.SessionID, t0.Add(3*time.Minute)); ok {
		t.Fatal("account-wide revoke missed a session")
	}
}

// ------------------------------------------------------------------- exchange

// The phone → user mapping keeps EXISTING user UUIDs.
func existingByPhone(ctx context.Context, _ pgx.Tx, phone string) (string, error) {
	if phone == "+919000000001" {
		return existingUser, nil
	}
	return "", fmt.Errorf("unknown phone %s", phone)
}

func verified(now time.Time) VerifiedToken {
	return VerifiedToken{UID: "fb-uid-1", Phone: "+919000000001", AuthTime: now.Add(-30 * time.Second), Expires: now.Add(time.Hour)}
}

func TestP12_ExchangeIsOneTimeAndPreservesUUID(t *testing.T) {
	s := store(t)
	ctx := context.Background()
	raw := fmt.Sprintf("fake.idtoken.%d", time.Now().UnixNano())
	iss, err := s.Exchange(ctx, raw, verified(t0), "key-1", "dev-1", t0, existingByPhone)
	if err != nil {
		t.Fatal(err)
	}
	var user string
	if err := s.DB.QueryRow(ctx, `select user_id from auth_spike.sessions where id = $1`, iss.SessionID).Scan(&user); err != nil || user != existingUser {
		t.Fatalf("session user %q, want existing UUID %s (%v)", user, existingUser, err)
	}
	if _, err := s.Exchange(ctx, raw, verified(t0), "key-2", "dev-attacker", t0.Add(time.Second), existingByPhone); !errors.Is(err, ErrTokenUsed) {
		t.Fatalf("replay with another key: %v, want token_already_used", err)
	}
}

func TestP13_RetryAfterLostResponseGetsSameSession(t *testing.T) {
	s := store(t)
	ctx := context.Background()
	raw := fmt.Sprintf("fake.idtoken.%d", time.Now().UnixNano())
	a, err := s.Exchange(ctx, raw, verified(t0), "key-r", "dev-1", t0, existingByPhone)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Exchange(ctx, raw, verified(t0), "key-r", "dev-1", t0.Add(3*time.Second), existingByPhone)
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatal("identical retry returned a different session")
	}
}

func TestP14_ConcurrentDuplicateExchanges(t *testing.T) {
	s := store(t)
	ctx := context.Background()
	for _, sameKey := range []bool{true, false} {
		raw := fmt.Sprintf("fake.idtoken.%v.%d", sameKey, time.Now().UnixNano())
		var mu sync.Mutex
		sessions := map[string]int{}
		used := 0
		var wg sync.WaitGroup
		for i := 0; i < 30; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				key := "same"
				if !sameKey {
					key = fmt.Sprint("k", i)
				}
				iss, err := s.Exchange(ctx, raw, verified(t0), key, "dev", t0, existingByPhone)
				mu.Lock()
				defer mu.Unlock()
				switch {
				case err == nil:
					sessions[iss.SessionID]++
				case errors.Is(err, ErrTokenUsed):
					used++
				default:
					t.Errorf("unexpected: %v", err)
				}
			}()
		}
		wg.Wait()
		if len(sessions) != 1 {
			t.Fatalf("sameKey=%v: %d distinct sessions, want 1", sameKey, len(sessions))
		}
		if sameKey && used != 0 {
			t.Fatalf("identical retries were rejected: %d", used)
		}
		if !sameKey && used != 29 {
			t.Fatalf("different keys: %d rejected, want 29", used)
		}
		t.Logf("sameKey=%v: sessions=%v rejected=%d", sameKey, sessions, used)
	}
}

func TestP15_StaleFirebaseSignInRejected(t *testing.T) {
	s := store(t)
	v := verified(t0)
	v.AuthTime = t0.Add(-6 * time.Minute)
	if _, err := s.Exchange(context.Background(), "fake.stale", v, "k", "d", t0, existingByPhone); !errors.Is(err, ErrTokenStale) {
		t.Fatalf("auth_time 6 min old: %v, want firebase_token_stale", err)
	}
}
