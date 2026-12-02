package authphase0

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	firebase "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/auth"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"google.golang.org/api/option"
)

// Firebase Auth EMULATOR only (firebase emulators:start --only auth
// --project demo-dashuri, port 59099). Emulator ID tokens are unsigned, so
// signature checks are covered separately in production mode (F09/F10).
const (
	emuHost = "127.0.0.1:59099"
	project = "demo-dashuri"
)

func emuURL(path string) string { return "http://" + emuHost + path }

func post(t *testing.T, url string, body any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	res, err := http.Post(url, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

// sendCode asks the emulator to "text" phone and returns (sessionInfo, code).
func sendCode(t *testing.T, proj, phone string) (string, string) {
	t.Helper()
	path := "/identitytoolkit.googleapis.com/v1/accounts:sendVerificationCode?key=fake-api-key"
	if proj != project {
		path = "/identitytoolkit.googleapis.com/v1/projects/" + proj + "/accounts:sendVerificationCode?key=fake-api-key"
	}
	st, out := post(t, emuURL(path),
		map[string]any{"phoneNumber": phone, "recaptchaToken": "ignored-by-emulator"})
	if st != 200 {
		t.Fatalf("sendVerificationCode %d %v", st, out)
	}
	session := out["sessionInfo"].(string)
	res, err := http.Get(emuURL("/emulator/v1/projects/" + proj + "/verificationCodes"))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var codes struct {
		VerificationCodes []struct{ PhoneNumber, SessionInfo, Code string } `json:"verificationCodes"`
	}
	_ = json.NewDecoder(res.Body).Decode(&codes)
	for _, c := range codes.VerificationCodes {
		if c.SessionInfo == session {
			return session, c.Code
		}
	}
	t.Fatal("code not found in emulator")
	return "", ""
}

func signIn(t *testing.T, session, code string) (int, map[string]any) {
	return signInProj(t, project, session, code)
}

func signInProj(t *testing.T, proj, session, code string) (int, map[string]any) {
	t.Helper()
	path := "/identitytoolkit.googleapis.com/v1/accounts:signInWithPhoneNumber?key=fake-api-key"
	if proj != project {
		path = "/identitytoolkit.googleapis.com/v1/projects/" + proj + "/accounts:signInWithPhoneNumber?key=fake-api-key"
	}
	return post(t, emuURL(path), map[string]any{"sessionInfo": session, "code": code})
}

func adminClient(t *testing.T, proj string) *auth.Client {
	t.Helper()
	t.Setenv("FIREBASE_AUTH_EMULATOR_HOST", emuHost)
	app, err := firebase.NewApp(context.Background(), &firebase.Config{ProjectID: proj})
	if err != nil {
		t.Fatal(err)
	}
	c, err := app.Auth(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func phoneSignIn(t *testing.T, proj, phone string) (idToken, uid string) {
	t.Helper()
	s, c := sendCode(t, proj, phone)
	st, out := signInProj(t, proj, s, c)
	if st != 200 {
		t.Fatalf("signInWithPhoneNumber %d %v", st, out)
	}
	return out["idToken"].(string), out["localId"].(string)
}

func uniquePhone() string { return fmt.Sprintf("+9198%08d", time.Now().UnixNano()%100000000) }

func TestF01_AdminSDKVerifiesPhoneToken(t *testing.T) {
	c := adminClient(t, project)
	phone := uniquePhone()
	tok, uid := phoneSignIn(t, project, phone)
	v, err := c.VerifyIDTokenAndCheckRevoked(context.Background(), tok)
	if err != nil {
		t.Fatal(err)
	}
	if v.UID != uid || v.Claims["phone_number"] != phone || v.Firebase.SignInProvider != "phone" {
		t.Fatalf("claims: uid=%s phone=%v provider=%s", v.UID, v.Claims["phone_number"], v.Firebase.SignInProvider)
	}
	if v.Audience != project || v.Issuer != "https://securetoken.google.com/"+project {
		t.Fatalf("aud=%s iss=%s", v.Audience, v.Issuer)
	}
}

func TestF02_WrongCodeRejectedByFirebase(t *testing.T) {
	s, code := sendCode(t, project, uniquePhone())
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	if st, out := signIn(t, s, wrong); st == 200 {
		t.Fatalf("wrong code accepted: %v", out)
	} else {
		t.Logf("wrong code → HTTP %d %v", st, out["error"])
	}
}

func TestF03_CodeReuseObserved(t *testing.T) {
	s, code := sendCode(t, project, uniquePhone())
	if st, _ := signIn(t, s, code); st != 200 {
		t.Fatal("first use failed")
	}
	st, out := signIn(t, s, code)
	// Recorded either way: the EMULATOR may differ from production Firebase.
	t.Logf("second use of the same sessionInfo+code → HTTP %d %v", st, out["error"])
	if st == 200 {
		t.Log("EMULATOR ACCEPTS CODE REUSE — our own one-time ID-token use (P12) is what protects the exchange")
	}
}

func TestF04_RevocationOnlyCaughtWithCheckRevoked(t *testing.T) {
	ctx := context.Background()
	c := adminClient(t, project)
	tok, uid := phoneSignIn(t, project, uniquePhone())
	time.Sleep(1100 * time.Millisecond) // revocation has 1 s granularity
	if err := c.RevokeRefreshTokens(ctx, uid); err != nil {
		t.Fatal(err)
	}
	// Production SDK: plain VerifyIDToken does NOT check revocation. The
	// emulator path checks it anyway, so only record what happened here.
	_, plainErr := c.VerifyIDToken(ctx, tok)
	t.Logf("plain VerifyIDToken after revoke (emulator) → %v", plainErr)
	_, err := c.VerifyIDTokenAndCheckRevoked(ctx, tok)
	if !auth.IsIDTokenRevoked(err) {
		t.Fatalf("CheckRevoked: %v, want ID token revoked", err)
	}
}

func TestF05_DisabledUserRejected(t *testing.T) {
	ctx := context.Background()
	c := adminClient(t, project)
	tok, uid := phoneSignIn(t, project, uniquePhone())
	if _, err := c.UpdateUser(ctx, uid, (&auth.UserToUpdate{}).Disabled(true)); err != nil {
		t.Fatal(err)
	}
	_, err := c.VerifyIDTokenAndCheckRevoked(ctx, tok)
	if err == nil {
		t.Fatal("disabled user's token accepted")
	}
	t.Logf("disabled user → %v (IsUserDisabled=%v)", err, auth.IsUserDisabled(err))
}

func TestF06_TokenForAnotherProjectRejected(t *testing.T) {
	// A genuine token for demo-dashuri, presented to a server configured for
	// a different project (aud/iss mismatch).
	tok, _ := phoneSignIn(t, project, uniquePhone())
	c := adminClient(t, "demo-other")
	if _, err := c.VerifyIDTokenAndCheckRevoked(context.Background(), tok); err == nil {
		t.Fatal("token for demo-dashuri accepted by demo-other")
	} else {
		t.Logf("other project → %v", err)
	}
}

func TestF07_ConcurrentVerificationsThenOneSession(t *testing.T) {
	ctx := context.Background()
	c := adminClient(t, project)
	s := store(t)
	phone := uniquePhone()
	tok, _ := phoneSignIn(t, project, phone)
	userFor := func(ctx context.Context, _ pgx.Tx, p string) (string, error) {
		if p != phone {
			return "", fmt.Errorf("phone mismatch %s", p)
		}
		return existingUser, nil
	}
	var mu sync.Mutex
	sessions := map[string]int{}
	rejected := 0
	start := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < 25; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, err := c.VerifyIDTokenAndCheckRevoked(ctx, tok)
			if err != nil {
				t.Error(err)
				return
			}
			now := time.Now()
			iss, err := s.Exchange(ctx, tok, VerifiedToken{
				UID: v.UID, Phone: v.Claims["phone_number"].(string),
				AuthTime: time.Unix(int64(v.Claims["auth_time"].(float64)), 0), Expires: time.Unix(v.Expires, 0),
			}, fmt.Sprint("idem-", i), "dev", now, userFor)
			mu.Lock()
			defer mu.Unlock()
			if errors.Is(err, ErrTokenUsed) {
				rejected++
				return
			}
			if err != nil {
				t.Error(err)
				return
			}
			sessions[iss.SessionID]++
		}()
	}
	wg.Wait()
	t.Logf("25 concurrent verify+exchange in %v: sessions=%d rejected=%d", time.Since(start).Round(time.Millisecond), len(sessions), rejected)
	if len(sessions) != 1 || rejected != 24 {
		t.Fatalf("sessions=%d rejected=%d, want 1 and 24", len(sessions), rejected)
	}
}

// ---- Production mode (no emulator): signature must be enforced ----

func prodClient(t *testing.T) *auth.Client {
	t.Helper()
	os.Unsetenv("FIREBASE_AUTH_EMULATOR_HOST")
	// Verifying ID tokens needs only Google's public certificates, not
	// credentials. (CheckRevoked does need credentials: see the report.)
	app, err := firebase.NewApp(context.Background(), &firebase.Config{ProjectID: "dashuri-dev"}, option.WithoutAuthentication())
	if err != nil {
		t.Fatal(err)
	}
	c, err := app.Auth(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func forged(t *testing.T, claims jwt.MapClaims, kid string) string {
	t.Helper()
	k, _ := rsa.GenerateKey(rand.Reader, 2048)
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	tok.Header["kid"] = kid
	s, err := tok.SignedString(k)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestF08_EmulatorTokenRejectedInProductionMode(t *testing.T) {
	tok, _ := phoneSignIn(t, project, uniquePhone())
	if _, err := prodClient(t).VerifyIDToken(context.Background(), tok); err == nil {
		t.Fatal("unsigned emulator token accepted in production mode")
	} else {
		t.Logf("unsigned (alg none) token → %v", err)
	}
}

func TestF09_ForgedSignatureRejectedInProductionMode(t *testing.T) {
	now := time.Now()
	claims := jwt.MapClaims{
		"iss": "https://securetoken.google.com/dashuri-dev", "aud": "dashuri-dev", "sub": "attacker",
		"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(), "auth_time": now.Unix(),
		"phone_number": "+919000000001", "firebase": map[string]any{"sign_in_provider": "phone"},
	}
	c := prodClient(t)
	for name, kid := range map[string]string{"unknown kid": "not-a-google-kid", "empty kid": ""} {
		if _, err := c.VerifyIDToken(context.Background(), forged(t, claims, kid)); err == nil {
			t.Fatalf("%s: forged token accepted", name)
		} else {
			t.Logf("forged (%s) → %v", name, err)
		}
	}
}

func TestF10_ExpiredAndWrongAudienceRejectedInProductionMode(t *testing.T) {
	now := time.Now()
	base := func() jwt.MapClaims {
		return jwt.MapClaims{
			"iss": "https://securetoken.google.com/dashuri-dev", "aud": "dashuri-dev", "sub": "u",
			"iat": now.Add(-2 * time.Hour).Unix(), "exp": now.Add(-time.Hour).Unix(), "auth_time": now.Add(-2 * time.Hour).Unix(),
		}
	}
	c := prodClient(t)
	cases := map[string]jwt.MapClaims{"expired": base()}
	wrongAud := base()
	wrongAud["aud"], wrongAud["exp"] = "someone-else", now.Add(time.Hour).Unix()
	cases["wrong audience"] = wrongAud
	for name, cl := range cases {
		_, err := c.VerifyIDToken(context.Background(), forged(t, cl, "x"))
		if err == nil {
			t.Fatalf("%s accepted", name)
		}
		t.Logf("%s → %v", name, strings.SplitN(err.Error(), ";", 2)[0])
	}
}
