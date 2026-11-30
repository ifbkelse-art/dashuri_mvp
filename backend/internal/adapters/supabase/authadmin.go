package supabase

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"dashuri/backend/internal/modules/phoneauth"
)

// PhoneUserLookup finds the Supabase Auth user id for a phone number stored
// the way Supabase stores it (digits only, country code first, no "+").
// Returns "" when no user has that phone.
type PhoneUserLookup interface {
	AuthUserIDByPhone(ctx context.Context, phoneDigits string) (string, error)
}

// AuthAdmin issues Supabase sessions for phone numbers the API has already
// verified through its own OTP provider (phoneauth). It uses the Auth admin
// API with a server-held secret key:
//
//  1. find the user by phone (database function), or create it with the
//     phone marked confirmed;
//  2. set a fresh random password (never stored, never reused);
//  3. sign in with phone + that password to get a normal session.
//
// The resulting access and refresh tokens are ordinary Supabase tokens, so
// refresh, sign-out and the API's JWT check work as before.
type AuthAdmin struct {
	BaseURL string // SUPABASE_URL
	APIKey  string // SUPABASE_AUTH_ADMIN_KEY (secret / service role)
	Lookup  PhoneUserLookup
	Client  *http.Client
}

var _ phoneauth.SessionIssuer = AuthAdmin{}

// ErrAuthAdminNotConfigured means SUPABASE_URL, the admin key or the lookup is missing.
var ErrAuthAdminNotConfigured = errors.New("supabase auth admin: not configured")

// Configured reports whether sessions can be issued.
func (a AuthAdmin) Configured() bool { return a.BaseURL != "" && a.APIKey != "" && a.Lookup != nil }

// SessionForPhone returns a session for an E.164 phone number (+91…).
func (a AuthAdmin) SessionForPhone(ctx context.Context, e164 string) (phoneauth.Session, error) {
	if !a.Configured() {
		return phoneauth.Session{}, ErrAuthAdminNotConfigured
	}
	digits := strings.TrimPrefix(e164, "+")
	password, err := randomPassword()
	if err != nil {
		return phoneauth.Session{}, err
	}
	id, err := a.Lookup.AuthUserIDByPhone(ctx, digits)
	if err != nil {
		return phoneauth.Session{}, err
	}
	if id == "" {
		status, body, err := a.call(ctx, http.MethodPost, "/auth/v1/admin/users",
			map[string]any{"phone": digits, "phone_confirm": true, "password": password})
		if err != nil {
			return phoneauth.Session{}, err
		}
		switch {
		case status == http.StatusOK || status == http.StatusCreated:
		case status == http.StatusUnprocessableEntity && strings.Contains(string(body), "phone_exists"):
			// Created by a concurrent sign-in: look it up and set the password.
			if id, err = a.Lookup.AuthUserIDByPhone(ctx, digits); err != nil {
				return phoneauth.Session{}, err
			}
			if id == "" {
				return phoneauth.Session{}, errors.New("supabase auth admin: phone exists but user not found")
			}
		default:
			return phoneauth.Session{}, fmt.Errorf("supabase auth admin: create user failed (http %d, %s)", status, errorCode(body))
		}
	}
	if id != "" {
		status, body, err := a.call(ctx, http.MethodPut, "/auth/v1/admin/users/"+id,
			map[string]any{"password": password, "phone_confirm": true})
		if err != nil {
			return phoneauth.Session{}, err
		}
		if status != http.StatusOK {
			return phoneauth.Session{}, fmt.Errorf("supabase auth admin: update user failed (http %d, %s)", status, errorCode(body))
		}
	}

	status, body, err := a.call(ctx, http.MethodPost, "/auth/v1/token?grant_type=password",
		map[string]any{"phone": digits, "password": password})
	if err != nil {
		return phoneauth.Session{}, err
	}
	if status == http.StatusBadRequest && strings.Contains(string(body), "user_banned") {
		return phoneauth.Session{}, phoneauth.ErrUserBlocked
	}
	if status != http.StatusOK {
		return phoneauth.Session{}, fmt.Errorf("supabase auth admin: sign-in failed (http %d, %s)", status, errorCode(body))
	}
	var s phoneauth.Session
	if err := json.Unmarshal(body, &s); err != nil || s.AccessToken == "" || s.RefreshToken == "" {
		return phoneauth.Session{}, errors.New("supabase auth admin: sign-in returned no session")
	}
	return s, nil
}

func (a AuthAdmin) call(ctx context.Context, method, path string, in any) (int, []byte, error) {
	b, err := json.Marshal(in)
	if err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(a.BaseURL, "/")+path, bytes.NewReader(b))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("apikey", a.APIKey)
	// Legacy service_role keys are JWTs and also go in Authorization. New
	// sb_secret_ keys are not JWTs: the gateway accepts them in apikey only.
	if strings.HasPrefix(a.APIKey, "eyJ") {
		req.Header.Set("Authorization", "Bearer "+a.APIKey)
	}
	hc := a.Client
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("supabase auth admin: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	return resp.StatusCode, body, nil
}

// errorCode extracts Supabase's error code for logs (never the whole body,
// which may carry personal data).
func errorCode(body []byte) string {
	var e struct {
		ErrorCode string `json:"error_code"`
		Code      any    `json:"code"`
		Error     string `json:"error"`
	}
	_ = json.Unmarshal(body, &e)
	switch {
	case e.ErrorCode != "":
		return e.ErrorCode
	case e.Error != "":
		return e.Error
	case e.Code != nil:
		return fmt.Sprint(e.Code)
	}
	return "no error code"
}

// randomPassword is 32 random bytes, plus a fixed tail so it passes any
// "lower, upper, digit, symbol" password policy set on the project.
func randomPassword() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b) + "aZ9!", nil
}
