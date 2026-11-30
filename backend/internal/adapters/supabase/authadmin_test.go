package supabase

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"dashuri/backend/internal/modules/phoneauth"
)

type lookupFunc func(string) (string, error)

func (f lookupFunc) AuthUserIDByPhone(_ context.Context, p string) (string, error) { return f(p) }

func TestSessionForPhoneExistingUser(t *testing.T) {
	var setPassword string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("apikey") != "svc" {
			t.Errorf("missing apikey")
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.Method + " " + r.URL.Path {
		case "PUT /auth/v1/admin/users/u-1":
			setPassword, _ = body["password"].(string)
			w.Write([]byte(`{"id":"u-1"}`))
		case "POST /auth/v1/token":
			if r.URL.Query().Get("grant_type") != "password" || body["phone"] != "919876543210" || body["password"] != setPassword || setPassword == "" {
				t.Errorf("bad sign-in %v", body)
			}
			w.Write([]byte(`{"access_token":"at","refresh_token":"rt","token_type":"bearer","expires_in":3600,"expires_at":1}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()
	a := AuthAdmin{BaseURL: srv.URL, APIKey: "svc", Client: srv.Client(), Lookup: lookupFunc(func(p string) (string, error) {
		if p != "919876543210" {
			t.Errorf("lookup %q", p)
		}
		return "u-1", nil
	})}
	s, err := a.SessionForPhone(context.Background(), "+919876543210")
	if err != nil || s.AccessToken != "at" || s.RefreshToken != "rt" {
		t.Fatalf("%+v %v", s, err)
	}
}

func TestSessionForPhoneNewUserAndBanned(t *testing.T) {
	created := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.Method + " " + r.URL.Path {
		case "POST /auth/v1/admin/users":
			if body["phone_confirm"] != true || body["phone"] != "919876543210" {
				t.Errorf("bad create %v", body)
			}
			created = true
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`{"id":"new"}`))
		case "POST /auth/v1/token":
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error_code":"user_banned"}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()
	a := AuthAdmin{BaseURL: srv.URL, APIKey: "svc", Client: srv.Client(), Lookup: lookupFunc(func(string) (string, error) { return "", nil })}
	_, err := a.SessionForPhone(context.Background(), "+919876543210")
	if !created || !errors.Is(err, phoneauth.ErrUserBlocked) {
		t.Fatalf("created=%v err=%v", created, err)
	}
	if _, err := (AuthAdmin{}).SessionForPhone(context.Background(), "+919876543210"); !errors.Is(err, ErrAuthAdminNotConfigured) {
		t.Fatalf("unconfigured: %v", err)
	}
}
