// Package firebase verifies Firebase Authentication ID tokens for phone
// sign-in (phoneauth.TokenVerifier).
//
// A Firebase ID token is an RS256 JWT signed by Google's securetoken service.
// It is valid when (https://firebase.google.com/docs/auth/admin/verify-id-tokens):
// the signature matches a current Google key, `aud` is the Firebase project
// id, `iss` is https://securetoken.google.com/<project id>, `exp` is in the
// future, `iat` and `auth_time` are in the past, and `sub` is non-empty.
// We also require the sign-in method to be phone and a phone_number claim.
package firebase

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/MicahParks/keyfunc/v3"
	"github.com/golang-jwt/jwt/v5"

	"dashuri/backend/internal/modules/phoneauth"
)

// JWKSURL serves Google's securetoken signing keys as a JWK set.
const JWKSURL = "https://www.googleapis.com/service_accounts/v1/jwk/securetoken@system.gserviceaccount.com"

// IDTokenVerifier verifies Firebase ID tokens for one project.
type IDTokenVerifier struct {
	ProjectID string
	JWKSURL   string // defaults to JWKSURL; tests point it elsewhere
	// Keyfunc overrides the JWKS lookup (tests).
	Keyfunc jwt.Keyfunc
	Now     func() time.Time

	once    sync.Once
	kf      keyfunc.Keyfunc
	initErr error
}

var _ phoneauth.TokenVerifier = (*IDTokenVerifier)(nil)

type claims struct {
	jwt.RegisteredClaims
	AuthTime    int64  `json:"auth_time"`
	PhoneNumber string `json:"phone_number"`
	Firebase    struct {
		SignInProvider string `json:"sign_in_provider"`
	} `json:"firebase"`
}

func (v *IDTokenVerifier) keyfunc(ctx context.Context) (jwt.Keyfunc, error) {
	if v.Keyfunc != nil {
		return v.Keyfunc, nil
	}
	v.once.Do(func() {
		url := v.JWKSURL
		if url == "" {
			url = JWKSURL
		}
		kf, err := keyfunc.NewDefaultCtx(context.WithoutCancel(ctx), []string{url})
		if err != nil {
			v.initErr = fmt.Errorf("firebase: load signing keys: %w", err)
			return
		}
		v.kf = kf
	})
	if v.initErr != nil {
		return nil, v.initErr
	}
	return v.kf.Keyfunc, nil
}

// PhoneFromIDToken returns the verified phone number in the token.
func (v *IDTokenVerifier) PhoneFromIDToken(ctx context.Context, raw string) (string, error) {
	if v.ProjectID == "" {
		return "", errors.New("firebase: project id not configured")
	}
	kf, err := v.keyfunc(ctx)
	if err != nil {
		return "", err
	}
	opts := []jwt.ParserOption{
		jwt.WithValidMethods([]string{"RS256"}),
		jwt.WithAudience(v.ProjectID),
		jwt.WithIssuer("https://securetoken.google.com/" + v.ProjectID),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
		jwt.WithLeeway(30 * time.Second),
	}
	if v.Now != nil {
		opts = append(opts, jwt.WithTimeFunc(v.Now))
	}
	var c claims
	if _, err := jwt.ParseWithClaims(raw, &c, kf, opts...); err != nil {
		return "", fmt.Errorf("%w: %v", phoneauth.ErrInvalidToken, err)
	}
	now := time.Now()
	if v.Now != nil {
		now = v.Now()
	}
	switch {
	case c.Subject == "":
		return "", fmt.Errorf("%w: no subject", phoneauth.ErrInvalidToken)
	case c.AuthTime == 0 || time.Unix(c.AuthTime, 0).After(now.Add(30*time.Second)):
		return "", fmt.Errorf("%w: bad auth_time", phoneauth.ErrInvalidToken)
	case c.Firebase.SignInProvider != "phone" || c.PhoneNumber == "":
		return "", fmt.Errorf("%w: not a phone sign-in", phoneauth.ErrInvalidToken)
	}
	return c.PhoneNumber, nil
}
