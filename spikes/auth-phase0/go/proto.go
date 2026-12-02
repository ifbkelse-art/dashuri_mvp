// Package authphase0 is a Phase 0 PROTOTYPE (not production code) of the
// Go-owned session design in docs/auth/GO_AUTH_PROPOSAL.md. It exists to
// test the risky parts — one-time Firebase token use, idempotent retries,
// refresh rotation and reuse detection under concurrency, absolute/idle
// expiry, and a rate-limit port with Postgres and Redis adapters.
package authphase0

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

// Policy from the founder's Decision 4 (2 Dec 2026).
const (
	AccessTTL       = 15 * time.Minute
	AbsoluteSession = 60 * 24 * time.Hour
	IdleSession     = 30 * 24 * time.Hour
	MaxAuthAge      = 5 * time.Minute // Firebase auth_time must be this recent
)

var (
	ErrRefreshInvalid  = errors.New("refresh_invalid")
	ErrRefreshReused   = errors.New("refresh_reused")
	ErrSessionRevoked  = errors.New("session_revoked")
	ErrSessionExpired  = errors.New("session_expired")
	ErrTokenUsed       = errors.New("token_already_used")
	ErrTokenStale      = errors.New("firebase_token_stale")
	ErrRetryInProgress = errors.New("exchange_in_progress")
)

// ---------------------------------------------------------------- rate limits

// RateStore is the port the auth logic depends on. Hit counts one event in
// the current fixed window and reports whether it is within limit.
type RateStore interface {
	Hit(ctx context.Context, key string, window time.Duration, limit int, now time.Time) (allowed bool, count int, err error)
}

// OnceStore claims a key exactly once until ttl.
type OnceStore interface {
	Claim(ctx context.Context, key string, ttl time.Duration) (first bool, err error)
}

type PGRate struct{ DB *pgxpool.Pool }

func (s PGRate) Hit(ctx context.Context, key string, window time.Duration, limit int, now time.Time) (bool, int, error) {
	start := now.Truncate(window)
	var n int
	err := s.DB.QueryRow(ctx, `
		insert into auth_spike.rate_counters (key, window_start, count, expires_at)
		values ($1, $2, 1, $3)
		on conflict (key, window_start) do update set count = auth_spike.rate_counters.count + 1
		returning count`, key, start, start.Add(window)).Scan(&n)
	if err != nil {
		return false, 0, err
	}
	return n <= limit, n, nil
}

type RedisRate struct{ R *redis.Client }

func (s RedisRate) Hit(ctx context.Context, key string, window time.Duration, limit int, now time.Time) (bool, int, error) {
	k := fmt.Sprintf("dsh:spike:%s:%d", key, now.Truncate(window).Unix())
	pipe := s.R.TxPipeline()
	incr := pipe.Incr(ctx, k)
	pipe.ExpireNX(ctx, k, window+time.Minute)
	if _, err := pipe.Exec(ctx); err != nil {
		return false, 0, err
	}
	n := int(incr.Val())
	return n <= limit, n, nil
}

type RedisOnce struct{ R *redis.Client }

func (s RedisOnce) Claim(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	return s.R.SetNX(ctx, "dsh:spike:once:"+key, 1, ttl).Result()
}

// ------------------------------------------------------------------- sessions

type Store struct {
	DB  *pgxpool.Pool
	Key []byte // 32-byte AES key sealing cached exchange results
}

func hash(s string) []byte { h := sha256.Sum256([]byte(s)); return h[:] }

func newOpaque() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return "drt_" + base64.RawURLEncoding.EncodeToString(b)
}

type Issued struct {
	SessionID    string
	RefreshToken string
}

// CreateSession starts a device session with its first refresh token.
func (s Store) CreateSession(ctx context.Context, tx pgx.Tx, userID, deviceID string, now time.Time) (Issued, error) {
	var sid string
	if err := tx.QueryRow(ctx, `
		insert into auth_spike.sessions (user_id, device_id, created_at, last_used_at, idle_expires_at, expires_at)
		values ($1, $2, $3, $3, $4, $5) returning id`,
		userID, deviceID, now, now.Add(IdleSession), now.Add(AbsoluteSession)).Scan(&sid); err != nil {
		return Issued{}, err
	}
	rt := newOpaque()
	if _, err := tx.Exec(ctx, `
		insert into auth_spike.refresh_tokens (session_id, token_hash, issued_at, expires_at)
		values ($1, $2, $3, least($4::timestamptz, $5::timestamptz))`, sid, hash(rt), now, now.Add(IdleSession), now.Add(AbsoluteSession)); err != nil {
		return Issued{}, err
	}
	return Issued{SessionID: sid, RefreshToken: rt}, nil
}

// RefreshGrace is how long a just-rotated refresh token may be presented
// again (lost response, parallel requests from the same app) and get the
// session's newest token back instead of triggering reuse detection.
const RefreshGrace = 10 * time.Second

// Refresh rotates a refresh token.
//   - Unused token → rotate: mark used, issue a child.
//   - Used token, presented again within RefreshGrace of its rotation, from
//     the session's own device, while the session is live → return the
//     session's newest token (no new rotation, nothing revoked).
//   - Used token otherwise (late, or another device) → theft signal:
//     revoke the whole session.
//   - The new token never outlives the session's absolute expiry.
//
// failAfterMark is a test hook that aborts after the old token is marked
// used (rollback test).
func (s Store) Refresh(ctx context.Context, token, deviceID string, now time.Time, failAfterMark bool) (Issued, error) {
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return Issued{}, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var (
		rtID, sid, sessDevice string
		usedAt                *time.Time
		rtExp                 time.Time
		revokedAt             *time.Time
		idleExp, absolute     time.Time
	)
	// Lock the SESSION row first: every refresh of one session is serialised,
	// so parallel requests see each other's rotation.
	err = tx.QueryRow(ctx, `
		select r.id, r.session_id, r.used_at, r.expires_at, s.revoked_at, s.idle_expires_at, s.expires_at, s.device_id
		  from auth_spike.refresh_tokens r join auth_spike.sessions s on s.id = r.session_id
		 where r.token_hash = $1
		 for update of s, r`, hash(token)).Scan(&rtID, &sid, &usedAt, &rtExp, &revokedAt, &idleExp, &absolute, &sessDevice)
	if errors.Is(err, pgx.ErrNoRows) {
		return Issued{}, ErrRefreshInvalid
	}
	if err != nil {
		return Issued{}, err
	}
	revoke := func(reason string) error {
		if _, err := tx.Exec(ctx, `update auth_spike.sessions set revoked_at = $2, revoked_reason = $3 where id = $1`, sid, now, reason); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	switch {
	case revokedAt != nil:
		return Issued{}, ErrSessionRevoked
	case !now.Before(absolute) || !now.Before(idleExp):
		return Issued{}, ErrSessionExpired
	case usedAt != nil:
		if deviceID == sessDevice && now.Sub(*usedAt) <= RefreshGrace {
			// Benign duplicate: hand back the newest token of this session.
			var sealed []byte
			err := tx.QueryRow(ctx, `
				select grace_enc from auth_spike.refresh_tokens
				 where session_id = $1 and used_at is null and grace_enc is not null and issued_at >= $2
				 order by issued_at desc limit 1`, sid, *usedAt).Scan(&sealed)
			if err == nil {
				raw, err := s.open(sealed)
				if err != nil {
					return Issued{}, err
				}
				return Issued{SessionID: sid, RefreshToken: raw}, tx.Commit(ctx)
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return Issued{}, err
			}
		}
		if err := revoke("refresh_reuse"); err != nil {
			return Issued{}, err
		}
		return Issued{}, ErrRefreshReused
	case !now.Before(rtExp):
		return Issued{}, ErrSessionExpired
	case deviceID != sessDevice:
		// A valid, unused token from another device: stolen.
		if err := revoke("refresh_cross_device"); err != nil {
			return Issued{}, err
		}
		return Issued{}, ErrRefreshReused
	}
	if _, err := tx.Exec(ctx, `update auth_spike.refresh_tokens set used_at = $2 where id = $1`, rtID, now); err != nil {
		return Issued{}, err
	}
	if failAfterMark {
		return Issued{}, errors.New("injected failure after marking used")
	}
	newIdle := now.Add(IdleSession)
	if newIdle.After(absolute) {
		newIdle = absolute // refresh can never extend past the absolute cap
	}
	if _, err := tx.Exec(ctx, `update auth_spike.sessions set last_used_at = $2, idle_expires_at = $3 where id = $1`, sid, now, newIdle); err != nil {
		return Issued{}, err
	}
	rt := newOpaque()
	sealed, err := s.seal(rt)
	if err != nil {
		return Issued{}, err
	}
	// grace_enc: the new token sealed with the server key, so a duplicate
	// within RefreshGrace can be answered. A cleanup job nulls it after the
	// grace window; only the hash is kept long-term.
	if _, err := tx.Exec(ctx, `
		insert into auth_spike.refresh_tokens (session_id, token_hash, parent_id, issued_at, expires_at, grace_enc)
		values ($1, $2, $3, $4, $5, $6)`, sid, hash(rt), rtID, now, newIdle, sealed); err != nil {
		return Issued{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Issued{}, err
	}
	return Issued{SessionID: sid, RefreshToken: rt}, nil
}

func (s Store) Revoke(ctx context.Context, sid, reason string, now time.Time) error {
	_, err := s.DB.Exec(ctx, `update auth_spike.sessions set revoked_at = $2, revoked_reason = $3 where id = $1 and revoked_at is null`, sid, now, reason)
	return err
}

func (s Store) RevokeAll(ctx context.Context, userID, reason string, now time.Time) (int64, error) {
	t, err := s.DB.Exec(ctx, `update auth_spike.sessions set revoked_at = $2, revoked_reason = $3 where user_id = $1 and revoked_at is null`, userID, now, reason)
	return t.RowsAffected(), err
}

// SessionActive is what the API middleware would check per request.
func (s Store) SessionActive(ctx context.Context, sid string, now time.Time) (bool, error) {
	var ok bool
	err := s.DB.QueryRow(ctx, `select exists (select 1 from auth_spike.sessions where id = $1 and revoked_at is null and $2 < expires_at and $2 < idle_expires_at)`, sid, now).Scan(&ok)
	return ok, err
}

// ------------------------------------------------------------------- exchange

// VerifiedToken is what the Firebase Admin SDK hands back.
type VerifiedToken struct {
	UID      string
	Phone    string
	AuthTime time.Time
	Expires  time.Time
}

// Exchange turns a verified Firebase ID token into one Dashuri session.
//   - A token is usable once. A retry with the SAME idempotency key (lost
//     response) gets the SAME session back; any other key gets 409.
//   - A concurrent duplicate waits briefly for the first to finish.
//   - userFor maps the verified phone to the Dashuri user id (existing UUID).
func (s Store) Exchange(ctx context.Context, rawToken string, v VerifiedToken, idemKey, deviceID string, now time.Time,
	userFor func(ctx context.Context, tx pgx.Tx, phone string) (string, error)) (Issued, error) {
	if now.Sub(v.AuthTime) > MaxAuthAge {
		return Issued{}, ErrTokenStale
	}
	th := hash(rawToken)
	for attempt := 0; attempt < 30; attempt++ {
		tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{})
		if err != nil {
			return Issued{}, err
		}
		tag, err := tx.Exec(ctx, `
			insert into auth_spike.firebase_token_uses (token_hash, idem_key, created_at, expires_at)
			values ($1, $2, $3, $4) on conflict (token_hash) do nothing`, th, idemKey, now, v.Expires)
		if err != nil {
			_ = tx.Rollback(ctx)
			return Issued{}, err
		}
		if tag.RowsAffected() == 1 {
			uid, err := userFor(ctx, tx, v.Phone)
			if err != nil {
				_ = tx.Rollback(ctx)
				return Issued{}, err
			}
			iss, err := s.CreateSession(ctx, tx, uid, deviceID, now)
			if err != nil {
				_ = tx.Rollback(ctx)
				return Issued{}, err
			}
			sealed, err := s.seal(iss.SessionID + "\n" + iss.RefreshToken)
			if err != nil {
				_ = tx.Rollback(ctx)
				return Issued{}, err
			}
			if _, err := tx.Exec(ctx, `update auth_spike.firebase_token_uses set result_enc = $2 where token_hash = $1`, th, sealed); err != nil {
				_ = tx.Rollback(ctx)
				return Issued{}, err
			}
			return iss, tx.Commit(ctx)
		}
		_ = tx.Rollback(ctx)
		// Already claimed (committed): same key → replay the sealed result.
		var key string
		var sealed []byte
		err = s.DB.QueryRow(ctx, `select idem_key, result_enc from auth_spike.firebase_token_uses where token_hash = $1`, th).Scan(&key, &sealed)
		if errors.Is(err, pgx.ErrNoRows) {
			// The claimer's transaction is still open (insert waited on it and
			// then lost) or rolled back: try again shortly.
			time.Sleep(100 * time.Millisecond)
			continue
		}
		if err != nil {
			return Issued{}, err
		}
		if key != idemKey {
			return Issued{}, ErrTokenUsed
		}
		if sealed == nil {
			time.Sleep(100 * time.Millisecond)
			continue
		}
		plain, err := s.open(sealed)
		if err != nil {
			return Issued{}, err
		}
		var iss Issued
		if _, err := fmt.Sscanf(plain, "%s\n%s", &iss.SessionID, &iss.RefreshToken); err != nil {
			return Issued{}, err
		}
		return iss, nil
	}
	return Issued{}, ErrRetryInProgress
}

func (s Store) seal(p string) ([]byte, error) {
	block, err := aes.NewCipher(s.Key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return g.Seal(nonce, nonce, []byte(p), nil), nil
}

func (s Store) open(b []byte) (string, error) {
	block, err := aes.NewCipher(s.Key)
	if err != nil {
		return "", err
	}
	g, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(b) < g.NonceSize() {
		return "", errors.New("sealed result too short")
	}
	p, err := g.Open(nil, b[:g.NonceSize()], b[g.NonceSize():], nil)
	return string(p), err
}
