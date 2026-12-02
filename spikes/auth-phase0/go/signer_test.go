package authphase0

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Founder item 3: signing hardening and privilege-escalation attempts.

const (
	userA = "11111111-1111-4111-8111-111111111111"
	userB = "22222222-2222-4222-8222-222222222222"
	sidA  = "5e5e5e5e-0000-4000-8000-0000000000aa"
)

func live() Principal {
	return Principal{UserID: userA, SessionID: sidA, AccountStatus: "active", SessionLive: true}
}

func issuers(t *testing.T) (RealtimeTokens, AccessTokens, Store) {
	t.Helper()
	s := store(t)
	now := func() time.Time { return time.Now() }
	return RealtimeTokens{Signer: NewLocalSigner("rt-key-1"), Audit: Audit{s.DB}, Now: now},
		AccessTokens{Signer: NewLocalSigner("api-key-1"), Audit: Audit{s.DB}, Now: now}, s
}

func claimsOf(t *testing.T, tok string) map[string]any {
	t.Helper()
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		t.Fatalf("not a JWS: %q", tok)
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func verify(tok string, s Signer, aud, iss string) error {
	_, err := jwt.Parse(tok, func(t *jwt.Token) (any, error) {
		if t.Header["kid"] != s.KeyID() {
			return nil, errors.New("unknown kid")
		}
		return s.Public(), nil
	}, jwt.WithValidMethods([]string{"ES256"}), jwt.WithAudience(aud), jwt.WithIssuer(iss), jwt.WithExpirationRequired())
	return err
}

func TestS01_RealtimeTokenHasExactlyTheFixedClaims(t *testing.T) {
	rt, _, _ := issuers(t)
	tok, err := rt.Issue(context.Background(), live())
	if err != nil {
		t.Fatal(err)
	}
	if err := verify(tok, rt.Signer, RealtimeAudience, RealtimeIssuer); err != nil {
		t.Fatalf("does not verify with the realtime public key: %v", err)
	}
	c := claimsOf(t, tok)
	if c["role"] != "authenticated" || c["sub"] != userA || c["sid"] != sidA || len(c) != 8 {
		t.Fatalf("claims %v", c)
	}
	if ttl := c["exp"].(float64) - c["iat"].(float64); ttl != RealtimeTTL.Seconds() {
		t.Fatalf("ttl %v s", ttl)
	}
}

func TestS02_GuardRejectsServiceRoleAndOtherRoles(t *testing.T) {
	for _, role := range []string{"service_role", "anon", "postgres", "supabase_admin", "Authenticated", ""} {
		c := realtimeClaims{Iss: RealtimeIssuer, Aud: RealtimeAudience, Sub: userA, Sid: sidA, Role: role,
			Iat: time.Now().Unix(), Exp: time.Now().Add(time.Minute).Unix(), Jti: "x"}
		if _, err := signGuarded(context.Background(), NewLocalSigner("k"), c); !errors.Is(err, ErrForbiddenRole) {
			t.Fatalf("role %q: %v, want ErrForbiddenRole", role, err)
		}
	}
}

func TestS03_GuardRejectsExtraOrAlteredClaims(t *testing.T) {
	cases := map[string]string{
		"extra claim":    `{"iss":"` + RealtimeIssuer + `","aud":"authenticated","sub":"` + userA + `","sid":"` + sidA + `","role":"authenticated","iat":1,"exp":2,"jti":"x","app_metadata":{"role":"admin"}}`,
		"wrong audience": `{"iss":"` + RealtimeIssuer + `","aud":"service_role","sub":"` + userA + `","sid":"` + sidA + `","role":"authenticated","iat":1,"exp":2,"jti":"x"}`,
		"wrong issuer":   `{"iss":"https://evil","aud":"authenticated","sub":"` + userA + `","sid":"` + sidA + `","role":"authenticated","iat":1,"exp":2,"jti":"x"}`,
		"long lifetime":  `{"iss":"` + RealtimeIssuer + `","aud":"authenticated","sub":"` + userA + `","sid":"` + sidA + `","role":"authenticated","iat":1,"exp":100000,"jti":"x"}`,
		"missing sid":    `{"iss":"` + RealtimeIssuer + `","aud":"authenticated","sub":"` + userA + `","role":"authenticated","iat":1,"exp":2,"jti":"x"}`,
	}
	for name, payload := range cases {
		if err := guardRealtimePayload([]byte(payload)); err == nil {
			t.Fatalf("%s: guard accepted it", name)
		}
	}
}

func TestS04_SuspendedBannedOrRevokedCannotGetRealtime(t *testing.T) {
	rt, _, _ := issuers(t)
	for name, p := range map[string]Principal{
		"suspended":       {UserID: userA, SessionID: sidA, AccountStatus: "suspended", SessionLive: true},
		"banned":          {UserID: userA, SessionID: sidA, AccountStatus: "banned", SessionLive: true},
		"revoked session": {UserID: userA, SessionID: sidA, AccountStatus: "active", SessionLive: false},
		"no user":         {UserID: "", SessionID: sidA, AccountStatus: "active", SessionLive: true},
		"non-uuid user":   {UserID: "service_role", SessionID: sidA, AccountStatus: "active", SessionLive: true},
	} {
		if _, err := rt.Issue(context.Background(), p); err == nil {
			t.Fatalf("%s: token issued", name)
		}
	}
}

func TestS05_RealtimeAndAPITokensAreNotInterchangeable(t *testing.T) {
	rt, api, _ := issuers(t)
	rtTok, _ := rt.Issue(context.Background(), live())
	apiTok, _ := api.Issue(context.Background(), live())
	if verify(rtTok, api.Signer, APIAudience, APIIssuer) == nil {
		t.Fatal("realtime token accepted as an API token")
	}
	if verify(apiTok, rt.Signer, RealtimeAudience, RealtimeIssuer) == nil {
		t.Fatal("API token accepted as a realtime token")
	}
	if claimsOf(t, apiTok)["role"] != nil {
		t.Fatal("API token must not carry a Postgres role at all")
	}
}

// ---- the HTTP surface: no generic signing, body ignored, identity from token ----

// realtimeHandler mirrors the proposed POST /v2/auth/realtime-token. The
// principal comes from the (already verified) access token; the body is
// never read.
func realtimeHandler(rt RealtimeTokens, access AccessTokens, lookup func(sub, sid string) Principal) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			http.Error(w, "unauthenticated", http.StatusUnauthorized)
			return
		}
		tok, err := jwt.Parse(raw, func(t *jwt.Token) (any, error) {
			if t.Header["kid"] != access.Signer.KeyID() {
				return nil, errors.New("unknown kid")
			}
			return access.Signer.Public(), nil
		}, jwt.WithValidMethods([]string{"ES256"}), jwt.WithAudience(APIAudience), jwt.WithIssuer(APIIssuer), jwt.WithExpirationRequired())
		if err != nil {
			http.Error(w, "unauthenticated", http.StatusUnauthorized)
			return
		}
		c := tok.Claims.(jwt.MapClaims)
		sub, _ := c["sub"].(string)
		sid, _ := c["sid"].(string)
		out, err := rt.Issue(r.Context(), lookup(sub, sid))
		if err != nil {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"token": out})
	})
}

func TestS06_HTTPBodyCannotChooseRoleOrUser(t *testing.T) {
	rt, api, _ := issuers(t)
	srv := httptest.NewServer(realtimeHandler(rt, api, func(sub, sid string) Principal {
		return Principal{UserID: sub, SessionID: sid, AccountStatus: "active", SessionLive: true}
	}))
	defer srv.Close()
	access, _ := api.Issue(context.Background(), live())
	body := `{"role":"service_role","sub":"` + userB + `","aud":"service_role","exp":9999999999,"claims":{"role":"service_role"}}`
	req, _ := http.NewRequest(http.MethodPost, srv.URL, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+access)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("status %v err %v", res.StatusCode, err)
	}
	var out map[string]string
	_ = json.NewDecoder(res.Body).Decode(&out)
	c := claimsOf(t, out["token"])
	if c["role"] != "authenticated" || c["sub"] != userA {
		t.Fatalf("escalation succeeded: %v", c)
	}
}

func TestS07_HTTPRejectsForgedOrWrongTokens(t *testing.T) {
	rt, api, _ := issuers(t)
	srv := httptest.NewServer(realtimeHandler(rt, api, func(sub, sid string) Principal {
		return Principal{UserID: sub, SessionID: sid, AccountStatus: "active", SessionLive: true}
	}))
	defer srv.Close()
	rtTok, _ := rt.Issue(context.Background(), live())
	attacker := AccessTokens{Signer: NewLocalSigner(api.Signer.KeyID()), Now: time.Now} // same kid, different key
	forged, _ := attacker.Issue(context.Background(), Principal{UserID: userB, SessionID: sidA, AccountStatus: "active", SessionLive: true})
	for name, bearer := range map[string]string{
		"none":                   "",
		"garbage":                "abc.def.ghi",
		"realtime token as auth": rtTok,
		"forged with same kid":   forged,
		"alg none":               "eyJhbGciOiJub25lIiwidHlwIjoiSldUIn0." + b64([]byte(`{"sub":"`+userB+`","aud":"dashuri-api","iss":"`+APIIssuer+`","exp":9999999999}`)) + ".",
	} {
		req, _ := http.NewRequest(http.MethodPost, srv.URL, nil)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s: status %d, want 401", name, res.StatusCode)
		}
	}
}

func TestS08_EveryIssuanceAndRefusalIsAudited(t *testing.T) {
	rt, _, s := issuers(t)
	ctx := context.Background()
	var before int
	_ = s.DB.QueryRow(ctx, `select count(*) from auth_spike.signing_audit where kid = 'rt-key-1'`).Scan(&before)
	tok, err := rt.Issue(ctx, live())
	if err != nil {
		t.Fatal(err)
	}
	_, _ = rt.Issue(ctx, Principal{UserID: userA, SessionID: sidA, AccountStatus: "suspended", SessionLive: true})
	rows, err := s.DB.Query(ctx, `select outcome, coalesce(jti,''), coalesce(reason,'') from auth_spike.signing_audit where kid = 'rt-key-1' order by id desc limit 2`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var o, j, r string
		_ = rows.Scan(&o, &j, &r)
		got = append(got, o+":"+r)
		if o == "issued" && j != claimsOf(t, tok)["jti"] {
			t.Fatal("audit jti does not match the issued token")
		}
	}
	if len(got) != 2 || got[0] != "refused:not_entitled:suspended" || got[1] != "issued:" {
		t.Fatalf("audit rows %v", got)
	}
	if _, err := s.DB.Exec(ctx, `delete from auth_spike.signing_audit where kid = 'rt-key-1'`); err == nil {
		t.Fatal("audit rows could be deleted")
	}
}

func TestS09_SignerFailureIssuesNothing(t *testing.T) {
	rt, _, _ := issuers(t)
	rt.Signer = failingSigner{rt.Signer}
	if tok, err := rt.Issue(context.Background(), live()); err == nil || tok != "" {
		t.Fatalf("token %q err %v; a KMS outage must fail closed", tok, err)
	}
}

type failingSigner struct{ Signer }

func (failingSigner) SignDigest(context.Context, []byte) ([]byte, error) {
	return nil, errors.New("kms unavailable")
}

func TestS10_DERToJOSEIsStrict(t *testing.T) {
	for _, bad := range [][]byte{nil, {0x30, 0x00}, []byte("not der"), append(mustDER(t), 0x00)} {
		if _, err := derToJOSE(bad); err == nil {
			t.Fatalf("accepted malformed signature %x", bad)
		}
	}
}

func mustDER(t *testing.T) []byte {
	t.Helper()
	d, err := NewLocalSigner("k").SignDigest(context.Background(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	return d
}
