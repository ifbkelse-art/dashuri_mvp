package firebase

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"dashuri/backend/internal/modules/phoneauth"
)

const project = "dashuri-dev"

func newKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func token(t *testing.T, key *rsa.PrivateKey, mutate func(m jwt.MapClaims)) string {
	t.Helper()
	now := time.Unix(1_800_000_000, 0)
	m := jwt.MapClaims{
		"iss": "https://securetoken.google.com/" + project, "aud": project,
		"sub": "firebase-uid", "iat": now.Add(-time.Minute).Unix(), "exp": now.Add(time.Hour).Unix(),
		"auth_time": now.Add(-time.Minute).Unix(), "phone_number": "+919876543210",
		"firebase": map[string]any{"sign_in_provider": "phone"},
	}
	if mutate != nil {
		mutate(m)
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, m)
	tok.Header["kid"] = "k1"
	s, err := tok.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func verifier(key *rsa.PrivateKey) *IDTokenVerifier {
	return &IDTokenVerifier{
		ProjectID: project,
		Keyfunc:   func(*jwt.Token) (any, error) { return &key.PublicKey, nil },
		Now:       func() time.Time { return time.Unix(1_800_000_000, 0) },
	}
}

func TestValidPhoneToken(t *testing.T) {
	key := newKey(t)
	phone, err := verifier(key).PhoneFromIDToken(context.Background(), token(t, key, nil))
	if err != nil || phone != "+919876543210" {
		t.Fatalf("%q %v", phone, err)
	}
}

func TestRejectsBadTokens(t *testing.T) {
	key, other := newKey(t), newKey(t)
	cases := map[string]string{
		"wrong signer":     token(t, other, nil),
		"wrong audience":   token(t, key, func(m jwt.MapClaims) { m["aud"] = "someone-else" }),
		"wrong issuer":     token(t, key, func(m jwt.MapClaims) { m["iss"] = "https://securetoken.google.com/someone-else" }),
		"expired":          token(t, key, func(m jwt.MapClaims) { m["exp"] = int64(1_799_999_000) }),
		"issued in future": token(t, key, func(m jwt.MapClaims) { m["iat"] = int64(1_800_000_600) }),
		"no subject":       token(t, key, func(m jwt.MapClaims) { m["sub"] = "" }),
		"no auth_time":     token(t, key, func(m jwt.MapClaims) { delete(m, "auth_time") }),
		"not phone":        token(t, key, func(m jwt.MapClaims) { m["firebase"] = map[string]any{"sign_in_provider": "password"} }),
		"no phone":         token(t, key, func(m jwt.MapClaims) { delete(m, "phone_number") }),
		"garbage":          "not-a-jwt",
	}
	for name, tok := range cases {
		if _, err := verifier(key).PhoneFromIDToken(context.Background(), tok); !errors.Is(err, phoneauth.ErrInvalidToken) {
			t.Errorf("%s: want ErrInvalidToken, got %v", name, err)
		}
	}
	// HS256 with the public key bytes must never be accepted (alg confusion).
	hs := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"aud": project})
	s, _ := hs.SignedString([]byte("x"))
	if _, err := verifier(key).PhoneFromIDToken(context.Background(), s); err == nil {
		t.Error("HS256 token accepted")
	}
	if _, err := (&IDTokenVerifier{}).PhoneFromIDToken(context.Background(), token(t, key, nil)); err == nil {
		t.Error("missing project id accepted")
	}
}
