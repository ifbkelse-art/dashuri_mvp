package authphase0

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	firebase "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/auth"
	"golang.org/x/oauth2"
	"google.golang.org/api/option"
)

// HOSTED DEV only (project dashuri-dev). Runs only when DEVIAM_PHASE is set:
//   before — the verifier SA has no Firebase role yet
//   after  — the SA has only projects/dashuri-dev/roles/firebaseAuthUserReader
// Tokens come from gcloud via env (never printed): SA_TOKEN (impersonated
// dashuri-auth-verifier), USER_TOKEN (the founder's gcloud login, used only
// to mint a test user and to revoke/delete it), DEV_API_KEY.

const devProject = "dashuri-dev"

func devEnv(t *testing.T, phase string) {
	t.Helper()
	if os.Getenv("DEVIAM_PHASE") != phase {
		t.Skip("set DEVIAM_PHASE=" + phase)
	}
	for _, k := range []string{"SA_TOKEN", "USER_TOKEN", "DEV_API_KEY", "VERIFIER_SA"} {
		if os.Getenv(k) == "" {
			t.Fatalf("%s not set", k)
		}
	}
}

func saClient(t *testing.T) *auth.Client {
	t.Helper()
	os.Unsetenv("FIREBASE_AUTH_EMULATOR_HOST")
	ts := oauth2.StaticTokenSource(&oauth2.Token{AccessToken: os.Getenv("SA_TOKEN")})
	app, err := firebase.NewApp(context.Background(), &firebase.Config{ProjectID: devProject}, option.WithTokenSource(ts))
	if err != nil {
		t.Fatal(err)
	}
	c, err := app.Auth(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func googleJSON(t *testing.T, method, url, bearer string, body any) (int, map[string]any) {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, url, r)
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
		req.Header.Set("X-Goog-User-Project", devProject)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func TestDEV01_WithoutRoleRevocationCheckIsDenied(t *testing.T) {
	devEnv(t, "before")
	_, err := saClient(t).GetUser(context.Background(), "phase0-does-not-exist")
	if err == nil || auth.IsUserNotFound(err) || !strings.Contains(err.Error(), "INSUFFICIENT_PERMISSION") {
		t.Fatalf("expected INSUFFICIENT_PERMISSION without the role, got %v", err)
	}
	t.Log("no role → INSUFFICIENT_PERMISSION (GetUser / revocation check impossible)")
}

// mintDevIDToken creates a throwaway user through a custom token signed by
// the verifier SA (IAM signJwt as the founder) and returns a REAL dev ID
// token (Google-signed).
func mintDevIDToken(t *testing.T, uid string) string {
	t.Helper()
	sa := os.Getenv("VERIFIER_SA")
	now := time.Now().Unix()
	payload, _ := json.Marshal(map[string]any{
		"iss": sa, "sub": sa, "uid": uid, "iat": now, "exp": now + 600,
		"aud": "https://identitytoolkit.googleapis.com/google.identity.identitytoolkit.v1.IdentityToolkit",
	})
	st, out := googleJSON(t, http.MethodPost,
		"https://iamcredentials.googleapis.com/v1/projects/-/serviceAccounts/"+sa+":signJwt",
		os.Getenv("USER_TOKEN"), map[string]string{"payload": string(payload)})
	if st != 200 {
		t.Fatalf("signJwt %d %v", st, out["error"])
	}
	custom := out["signedJwt"].(string)
	st, out = googleJSON(t, http.MethodPost,
		"https://identitytoolkit.googleapis.com/v1/accounts:signInWithCustomToken?key="+os.Getenv("DEV_API_KEY"), "",
		map[string]any{"token": custom, "returnSecureToken": true})
	if st != 200 {
		t.Fatalf("signInWithCustomToken %d %v", st, out["error"])
	}
	return out["idToken"].(string)
}

func deleteDevUser(t *testing.T, uid string) {
	st, out := googleJSON(t, http.MethodPost,
		"https://identitytoolkit.googleapis.com/v1/projects/"+devProject+"/accounts:delete",
		os.Getenv("USER_TOKEN"), map[string]any{"localId": uid})
	t.Logf("cleanup: delete test user %s → HTTP %d %v", uid, st, out["error"])
}

func TestDEV02_RevocationCheckWithLeastPrivilege(t *testing.T) {
	devEnv(t, "after")
	ctx := context.Background()
	uid := fmt.Sprintf("phase0-revocation-%d", time.Now().Unix())
	idToken := mintDevIDToken(t, uid)
	t.Cleanup(func() { deleteDevUser(t, uid) })
	c := saClient(t)

	v, err := c.VerifyIDTokenAndCheckRevoked(ctx, idToken)
	if err != nil {
		t.Fatalf("fresh real dev token rejected: %v", err)
	}
	if v.UID != uid || v.Audience != devProject || v.Issuer != "https://securetoken.google.com/"+devProject {
		t.Fatalf("claims uid=%s aud=%s iss=%s", v.UID, v.Audience, v.Issuer)
	}
	t.Logf("real dev token verified with signature + revocation check (SA with users.get only)")

	// Least privilege: the SA must NOT be able to change users.
	if err := c.RevokeRefreshTokens(ctx, uid); err == nil {
		t.Fatal("verifier SA could revoke tokens — role is broader than intended")
	} else {
		t.Logf("SA write attempt → denied: %v", strings.SplitN(err.Error(), "\n", 2)[0])
	}
	if _, err := c.UpdateUser(ctx, uid, (&auth.UserToUpdate{}).Disabled(true)); err == nil {
		t.Fatal("verifier SA could disable users")
	}

	// Revoke as an admin (founder credentials), then the SA must see it.
	time.Sleep(1100 * time.Millisecond)
	st, out := googleJSON(t, http.MethodPost,
		"https://identitytoolkit.googleapis.com/v1/projects/"+devProject+"/accounts:update",
		os.Getenv("USER_TOKEN"), map[string]any{"localId": uid, "validSince": fmt.Sprint(time.Now().Unix())})
	if st != 200 {
		t.Fatalf("admin revoke %d %v", st, out["error"])
	}
	_, err = c.VerifyIDTokenAndCheckRevoked(ctx, idToken)
	if !auth.IsIDTokenRevoked(err) {
		t.Fatalf("after revoke: %v, want revoked", err)
	}
	if _, err := c.VerifyIDToken(ctx, idToken); err != nil {
		t.Logf("plain VerifyIDToken after revoke → %v", err)
	} else {
		t.Logf("plain VerifyIDToken after revoke → ACCEPTED (production SDK does not check revocation; always use …AndCheckRevoked)")
	}

	// Disabled user.
	st, out = googleJSON(t, http.MethodPost,
		"https://identitytoolkit.googleapis.com/v1/projects/"+devProject+"/accounts:update",
		os.Getenv("USER_TOKEN"), map[string]any{"localId": uid, "disableUser": true})
	if st != 200 {
		t.Fatalf("admin disable %d %v", st, out["error"])
	}
	uid2 := uid + "-b"
	tok2 := mintDevIDToken(t, uid2)
	t.Cleanup(func() { deleteDevUser(t, uid2) })
	googleJSON(t, http.MethodPost, "https://identitytoolkit.googleapis.com/v1/projects/"+devProject+"/accounts:update",
		os.Getenv("USER_TOKEN"), map[string]any{"localId": uid2, "disableUser": true})
	if _, err := c.VerifyIDTokenAndCheckRevoked(ctx, tok2); !auth.IsUserDisabled(err) {
		t.Fatalf("disabled user: %v, want user disabled", err)
	}
	t.Log("disabled user → rejected by CheckRevoked")
}
