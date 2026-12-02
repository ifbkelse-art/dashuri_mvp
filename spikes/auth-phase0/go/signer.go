package authphase0

// Hardened token signing (founder item 3, 2 Dec 2026).
//
// Rules this file enforces:
//   - There is no generic "sign these claims" function or endpoint. Each
//     token kind has one constructor that builds the full claim set itself
//     from a server-verified Principal; callers cannot pass claims.
//   - The realtime token can only ever carry role "authenticated". A final
//     guard re-parses the payload and refuses anything else (service_role,
//     anon, extra or missing claims) before the signer is called.
//   - Realtime tokens and API access tokens use DIFFERENT keys, issuers and
//     audiences, so neither can stand in for the other.
//   - The private key never leaves the Signer. In production the Signer is
//     Cloud KMS (non-exportable key; Go sends a digest, KMS returns a
//     signature). LocalSigner exists for tests and local development only.
//   - Every issuance and every refusal is written to an append-only audit
//     table.

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/asn1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Signer signs a SHA-256 digest with a P-256 key it never reveals, returning
// an ASN.1 DER ECDSA signature (what Cloud KMS AsymmetricSign returns).
type Signer interface {
	KeyID() string
	SignDigest(ctx context.Context, digest []byte) (der []byte, err error)
	Public() *ecdsa.PublicKey
}

// LocalSigner: tests / local development only.
type LocalSigner struct {
	kid string
	key *ecdsa.PrivateKey
}

func NewLocalSigner(kid string) *LocalSigner {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	return &LocalSigner{kid: kid, key: k}
}

func (l *LocalSigner) KeyID() string             { return l.kid }
func (l *LocalSigner) Public() *ecdsa.PublicKey { return &l.key.PublicKey }
func (l *LocalSigner) SignDigest(_ context.Context, d []byte) ([]byte, error) {
	return l.key.Sign(rand.Reader, d, crypto.SHA256) // ASN.1 DER, like KMS
}

// derToJOSE converts an ASN.1 ECDSA signature to the 64-byte r||s form JWS
// requires (RFC 7518 §3.4).
func derToJOSE(der []byte) ([]byte, error) {
	var sig struct{ R, S *big.Int }
	rest, err := asn1.Unmarshal(der, &sig)
	if err != nil || len(rest) != 0 || sig.R == nil || sig.S == nil {
		return nil, errors.New("signer: malformed ECDSA signature")
	}
	out := make([]byte, 64)
	sig.R.FillBytes(out[:32])
	sig.S.FillBytes(out[32:])
	return out, nil
}

// Principal is the caller as established by the API middleware from a
// verified access token plus a live session/account lookup. It is the ONLY
// input to token issuance.
type Principal struct {
	UserID        string
	SessionID     string
	AccountStatus string // active | restricted | suspended | banned
	SessionLive   bool
}

var (
	ErrForbiddenRole    = errors.New("signing: only role=authenticated may be issued")
	ErrClaimShape       = errors.New("signing: unexpected claim set")
	ErrNotEntitled      = errors.New("signing: principal may not receive this token")
	errInvalidPrincipal = errors.New("signing: invalid principal")
)

const (
	RealtimeTTL      = 5 * time.Minute
	RealtimeIssuer   = "https://api.dashuri.app/realtime"
	RealtimeAudience = "authenticated"
	APIIssuer        = "https://api.dashuri.app"
	APIAudience      = "dashuri-api"
)

// realtimeClaims is the complete, fixed claim set of a realtime token.
type realtimeClaims struct {
	Iss  string `json:"iss"`
	Aud  string `json:"aud"`
	Sub  string `json:"sub"`
	Sid  string `json:"sid"`
	Role string `json:"role"`
	Iat  int64  `json:"iat"`
	Exp  int64  `json:"exp"`
	Jti  string `json:"jti"`
}

var allowedRealtimeKeys = map[string]bool{"iss": true, "aud": true, "sub": true, "sid": true, "role": true, "iat": true, "exp": true, "jti": true}

type Audit struct{ DB *pgxpool.Pool }

func (a Audit) record(ctx context.Context, kind, outcome string, p Principal, kid, jti string, exp time.Time, reason string) {
	if a.DB == nil {
		return
	}
	_, _ = a.DB.Exec(ctx, `insert into auth_spike.signing_audit (kind, outcome, user_id, session_id, kid, jti, expires_at, reason)
		values ($1, $2, nullif($3,'')::uuid, nullif($4,'')::uuid, $5, $6, $7, $8)`,
		kind, outcome, p.UserID, p.SessionID, kid, jti, nullTime(exp), reason)
}

func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}

// RealtimeTokens issues Supabase Realtime tokens.
type RealtimeTokens struct {
	Signer Signer
	Audit  Audit
	Now    func() time.Time
}

// Issue is the only way to obtain a realtime token.
func (r RealtimeTokens) Issue(ctx context.Context, p Principal) (string, error) {
	switch {
	case !isUUID(p.UserID) || !isUUID(p.SessionID):
		r.Audit.record(ctx, "realtime", "refused", p, r.Signer.KeyID(), "", time.Time{}, "invalid_principal")
		return "", errInvalidPrincipal
	case !p.SessionLive, p.AccountStatus == "suspended", p.AccountStatus == "banned":
		r.Audit.record(ctx, "realtime", "refused", p, r.Signer.KeyID(), "", time.Time{}, "not_entitled:"+p.AccountStatus)
		return "", ErrNotEntitled
	}
	now := r.Now()
	c := realtimeClaims{
		Iss: RealtimeIssuer, Aud: RealtimeAudience, Sub: p.UserID, Sid: p.SessionID,
		Role: "authenticated", Iat: now.Unix(), Exp: now.Add(RealtimeTTL).Unix(), Jti: newJTI(),
	}
	tok, err := signGuarded(ctx, r.Signer, c)
	if err != nil {
		r.Audit.record(ctx, "realtime", "refused", p, r.Signer.KeyID(), c.Jti, time.Time{}, err.Error())
		return "", err
	}
	r.Audit.record(ctx, "realtime", "issued", p, r.Signer.KeyID(), c.Jti, time.Unix(c.Exp, 0), "")
	return tok, nil
}

// signGuarded serialises the claims, re-parses them and refuses any token
// that is not exactly a role=authenticated realtime token, then signs.
// It is unexported and accepts only the realtimeClaims type.
func signGuarded(ctx context.Context, s Signer, c realtimeClaims) (string, error) {
	payload, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	if err := guardRealtimePayload(payload); err != nil {
		return "", err
	}
	return signJWS(ctx, s, payload)
}

func guardRealtimePayload(payload []byte) error {
	var m map[string]any
	if err := json.Unmarshal(payload, &m); err != nil {
		return ErrClaimShape
	}
	if m["role"] != "authenticated" {
		return ErrForbiddenRole
	}
	if len(m) != len(allowedRealtimeKeys) {
		return ErrClaimShape
	}
	for k := range m {
		if !allowedRealtimeKeys[k] {
			return ErrClaimShape
		}
	}
	if m["aud"] != RealtimeAudience || m["iss"] != RealtimeIssuer {
		return ErrClaimShape
	}
	exp, _ := m["exp"].(float64)
	iat, _ := m["iat"].(float64)
	if exp <= iat || time.Duration(exp-iat)*time.Second > RealtimeTTL {
		return ErrClaimShape
	}
	return nil
}

func signJWS(ctx context.Context, s Signer, payload []byte) (string, error) {
	header, _ := json.Marshal(map[string]string{"alg": "ES256", "typ": "JWT", "kid": s.KeyID()})
	input := b64(header) + "." + b64(payload)
	d := sha256.Sum256([]byte(input))
	der, err := s.SignDigest(ctx, d[:])
	if err != nil {
		return "", fmt.Errorf("signing: signer failed: %w", err)
	}
	sig, err := derToJOSE(der)
	if err != nil {
		return "", err
	}
	return input + "." + b64(sig), nil
}

// AccessTokens issues API access tokens (15 min) with their own key.
type AccessTokens struct {
	Signer Signer
	Audit  Audit
	Now    func() time.Time
}

func (a AccessTokens) Issue(ctx context.Context, p Principal) (string, error) {
	if !isUUID(p.UserID) || !isUUID(p.SessionID) || !p.SessionLive || p.AccountStatus == "banned" {
		a.Audit.record(ctx, "access", "refused", p, a.Signer.KeyID(), "", time.Time{}, "not_entitled")
		return "", ErrNotEntitled
	}
	now := a.Now()
	jti := newJTI()
	payload, _ := json.Marshal(map[string]any{
		"iss": APIIssuer, "aud": APIAudience, "sub": p.UserID, "sid": p.SessionID,
		"iat": now.Unix(), "exp": now.Add(AccessTTL).Unix(), "jti": jti,
	})
	tok, err := signJWS(ctx, a.Signer, payload)
	if err != nil {
		return "", err
	}
	a.Audit.record(ctx, "access", "issued", p, a.Signer.KeyID(), jti, now.Add(AccessTTL), "")
	return tok, nil
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func newJTI() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
				return false
			}
		}
	}
	return true
}
