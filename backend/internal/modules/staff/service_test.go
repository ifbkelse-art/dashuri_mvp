package staff

import (
	"context"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"dashuri/backend/internal/platform/apperr"
	"dashuri/backend/internal/platform/auth"
)

// ---------------------------------------------------------------- fake repo

type fakeRepo struct {
	members  map[string]*Member
	setup    map[string]string // token hash -> member id
	sessions map[string]*Session
	revoked  map[string]bool
	events   []Event
	n        int
}

func newFake() *fakeRepo {
	return &fakeRepo{members: map[string]*Member{}, setup: map[string]string{}, sessions: map[string]*Session{}, revoked: map[string]bool{}}
}

func (f *fakeRepo) id() string {
	f.n++
	return strings.Repeat("0", 8) + "-0000-0000-0000-" + strings.Repeat("0", 11) + string(rune('0'+f.n))
}

func (f *fakeRepo) MemberByEmail(_ context.Context, email string) (Member, error) {
	for _, m := range f.members {
		if m.Email == email && m.Status != "removed" {
			return *m, nil
		}
	}
	return Member{}, ErrNotFound
}
func (f *fakeRepo) MemberByID(_ context.Context, id string) (Member, error) {
	if m, ok := f.members[id]; ok {
		return *m, nil
	}
	return Member{}, ErrNotFound
}
func (f *fakeRepo) MemberBySetupToken(_ context.Context, h string) (Member, error) {
	if id, ok := f.setup[h]; ok {
		return *f.members[id], nil
	}
	return Member{}, ErrNotFound
}
func (f *fakeRepo) Members(context.Context) ([]Member, error) {
	var out []Member
	for _, m := range f.members {
		if m.Status != "removed" {
			out = append(out, *m)
		}
	}
	return out, nil
}
func (f *fakeRepo) CreateMember(_ context.Context, email, name, role, h string, exp time.Time, _ string) (string, error) {
	id := f.id()
	f.members[id] = &Member{ID: id, Email: email, Name: name, Role: role, Status: "invited", SetupExpiresAt: &exp}
	f.setup[h] = id
	return id, nil
}
func (f *fakeRepo) RecordFailure(_ context.Context, id string, lock time.Time, max int) error {
	m := f.members[id]
	m.FailedAttempts++
	if m.FailedAttempts >= max {
		m.LockedUntil = &lock
	}
	return nil
}
func (f *fakeRepo) RecordSignIn(_ context.Context, id string, step int64) error {
	m := f.members[id]
	m.FailedAttempts, m.LockedUntil = 0, nil
	if step > m.TOTPLastStep {
		m.TOTPLastStep = step
	}
	return nil
}
func (f *fakeRepo) SetPendingTOTP(_ context.Context, id string, s []byte) error {
	f.members[id].TOTPPending = s
	return nil
}
func (f *fakeRepo) CompleteSetup(_ context.Context, id, ph string, s []byte, step int64) error {
	m := f.members[id]
	m.PasswordHash, m.TOTPSecret, m.TOTPPending, m.TOTPLastStep, m.Status = ph, s, nil, step, "active"
	for h, mid := range f.setup {
		if mid == id {
			delete(f.setup, h)
		}
	}
	return nil
}
func (f *fakeRepo) SetStatus(_ context.Context, id, st string) error {
	f.members[id].Status = st
	return nil
}
func (f *fakeRepo) ResetMember(_ context.Context, id, h string, exp time.Time) error {
	m := f.members[id]
	m.Status, m.PasswordHash, m.TOTPSecret, m.SetupExpiresAt = "invited", "", nil, &exp
	f.setup[h] = id
	return nil
}
func (f *fakeRepo) CreateSession(_ context.Context, s Session) error {
	s.ID = f.id()
	f.sessions[s.TokenHash] = &s
	return nil
}
func (f *fakeRepo) SessionByToken(_ context.Context, h, kind string, now time.Time) (Session, error) {
	s, ok := f.sessions[h]
	if !ok || s.Kind != kind || f.revoked[s.ID] || !s.ExpiresAt.After(now) {
		return Session{}, ErrNotFound
	}
	return *s, nil
}
func (f *fakeRepo) BumpAttempts(_ context.Context, id string) error {
	for _, s := range f.sessions {
		if s.ID == id {
			s.Attempts++
		}
	}
	return nil
}
func (f *fakeRepo) TouchSession(context.Context, string, time.Time) error { return nil }
func (f *fakeRepo) RevokeSession(_ context.Context, id string) error {
	f.revoked[id] = true
	return nil
}
func (f *fakeRepo) RevokeAll(_ context.Context, mid string) error {
	for _, s := range f.sessions {
		if s.MemberID == mid {
			f.revoked[s.ID] = true
		}
	}
	return nil
}
func (f *fakeRepo) AddEvent(_ context.Context, e Event) error {
	f.events = append(f.events, e)
	return nil
}

// ---------------------------------------------------------------- helpers

type world struct {
	t    *testing.T
	repo *fakeRepo
	svc  *Service
	now  time.Time
}

func newWorld(t *testing.T) *world {
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	sealer, err := NewSealer(key)
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, repo: newFake(), now: time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)}
	w.svc = NewService(Deps{Repo: w.repo, Sealer: sealer, Now: func() time.Time { return w.now }})
	return w
}

func code(t *testing.T, w *world, secretB32 string, at time.Time) string {
	t.Helper()
	secret, err := b32.DecodeString(secretB32)
	if err != nil {
		t.Fatal(err)
	}
	return totpCode(secret, at.Unix()/totpPeriod)
}

func wantCode(t *testing.T, err error, c string) {
	t.Helper()
	e := apperr.As(err)
	if e == nil || e.Code != c {
		t.Fatalf("want error %q, got %v", c, err)
	}
}

// bootstrap creates an invited owner and completes setup; returns the
// authenticator secret and the session token.
func (w *world) setup(email, role, password string) (secret, token string) {
	tok, hash, _ := newToken()
	id, _ := w.repo.CreateMember(context.Background(), email, "Name "+role, role, hash, w.now.Add(SetupTTL), "")
	_ = id
	info, err := w.svc.SetupStart(context.Background(), tok)
	if err != nil {
		w.t.Fatal(err)
	}
	out, err := w.svc.SetupComplete(context.Background(), tok, password, code(w.t, w, info.Secret, w.now), "ip", "ua")
	if err != nil {
		w.t.Fatal(err)
	}
	return info.Secret, out.Token
}

func (w *world) principal(token string) auth.Principal {
	p, err := w.svc.Authenticate(context.Background(), token)
	if err != nil {
		w.t.Fatal(err)
	}
	return p
}

// ---------------------------------------------------------------- tests

func TestTOTPMatchesRFC6238Vector(t *testing.T) {
	// RFC 6238 appendix B, SHA-1, T = 59 s -> 94287082 (8 digits); 6 digits = 287082.
	if got := totpCode([]byte("12345678901234567890"), 59/30); got != "287082" {
		t.Fatalf("got %s", got)
	}
}

func TestPasswordHashRoundTrip(t *testing.T) {
	h, err := hashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !checkPassword(h, "correct horse battery") || checkPassword(h, "wrong") {
		t.Fatal("password check broken")
	}
}

func TestSetupThenSignIn(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	secret, tok := w.setup("owner@example.com", RoleOwner, "a long owner password")
	p := w.principal(tok)
	if !p.IsOwner() || !p.Has(auth.RoleAdmin) || !p.Has(auth.RoleFinance) || !p.Has(auth.RoleModerator) {
		t.Fatalf("principal %+v", p)
	}

	// Setup link is single-use.
	w.now = w.now.Add(2 * time.Minute)
	ch, err := w.svc.Login(ctx, "OWNER@example.com ", "a long owner password", "ip")
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.svc.VerifyCode(ctx, ch.Challenge, "000000", "ip", "ua")
	wantCode(t, err, "invalid_code")
	out, err := w.svc.VerifyCode(ctx, ch.Challenge, code(t, w, secret, w.now), "ip", "ua")
	if err != nil {
		t.Fatal(err)
	}
	w.principal(out.Token)

	// The same code (same step) is never accepted twice.
	ch2, _ := w.svc.Login(ctx, "owner@example.com", "a long owner password", "ip")
	_, err = w.svc.VerifyCode(ctx, ch2.Challenge, code(t, w, secret, w.now), "ip", "ua")
	wantCode(t, err, "invalid_code")

	// The challenge cannot be used as a session, nor after it was used.
	_, err = w.svc.Authenticate(ctx, ch.Challenge)
	wantCode(t, err, "unauthenticated")

	// Logout ends the session.
	if err := w.svc.Logout(ctx, out.Token); err != nil {
		t.Fatal(err)
	}
	_, err = w.svc.Authenticate(ctx, out.Token)
	wantCode(t, err, "unauthenticated")

	// Sessions expire after 12 hours.
	w.now = w.now.Add(SessionTTL + time.Minute)
	_, err = w.svc.Authenticate(ctx, tok)
	wantCode(t, err, "unauthenticated")
}

func TestWrongPasswordLocksAfterFive(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	w.setup("owner@example.com", RoleOwner, "a long owner password")
	for i := 0; i < MaxFailures; i++ {
		_, err := w.svc.Login(ctx, "owner@example.com", "nope", "ip")
		wantCode(t, err, "invalid_credentials")
	}
	_, err := w.svc.Login(ctx, "owner@example.com", "a long owner password", "ip")
	wantCode(t, err, "locked")
	w.now = w.now.Add(LockFor + time.Second)
	if _, err := w.svc.Login(ctx, "owner@example.com", "a long owner password", "ip"); err != nil {
		t.Fatal(err)
	}
	// Unknown email: same answer as a wrong password.
	_, err = w.svc.Login(ctx, "nobody@example.com", "x", "ip")
	wantCode(t, err, "invalid_credentials")
}

func TestSetupRules(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	tok, hash, _ := newToken()
	_, _ = w.repo.CreateMember(ctx, "a@example.com", "A", RoleAdmin, hash, w.now.Add(SetupTTL), "")
	info, err := w.svc.SetupStart(ctx, tok)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(info.OtpauthURI, "otpauth://totp/Dashuri%20Admin:a@example.com?") {
		t.Fatalf("uri %s", info.OtpauthURI)
	}
	_, err = w.svc.SetupComplete(ctx, tok, "short", code(t, w, info.Secret, w.now), "", "")
	wantCode(t, err, "validation_failed")
	_, err = w.svc.SetupComplete(ctx, tok, "a long enough password", "123456", "", "")
	wantCode(t, err, "invalid_code")
	_, err = w.svc.SetupStart(ctx, "not-a-token")
	wantCode(t, err, "setup_link_invalid")
	w.now = w.now.Add(SetupTTL + time.Second)
	_, err = w.svc.SetupStart(ctx, tok)
	wantCode(t, err, "setup_link_invalid")
}

func TestOwnerManagesAdmin(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	_, ownerTok := w.setup("owner@example.com", RoleOwner, "a long owner password")
	owner := w.principal(ownerTok)

	inv, err := w.svc.Invite(ctx, owner, " Admin@Example.com", "Second Admin", "ip")
	if err != nil {
		t.Fatal(err)
	}
	if inv.Member.Email != "admin@example.com" || inv.Member.Role != RoleAdmin || inv.SetupToken == "" {
		t.Fatalf("invite %+v", inv)
	}
	_, err = w.svc.Invite(ctx, owner, "admin@example.com", "Again", "ip")
	wantCode(t, err, "email_taken")

	info, _ := w.svc.SetupStart(ctx, inv.SetupToken)
	out, err := w.svc.SetupComplete(ctx, inv.SetupToken, "the admin password", code(t, w, info.Secret, w.now), "", "")
	if err != nil {
		t.Fatal(err)
	}
	admin := w.principal(out.Token)
	if admin.IsOwner() || !admin.Has(auth.RoleAdmin) {
		t.Fatalf("admin %+v", admin)
	}

	// An admin cannot manage staff, and nobody can touch the owner.
	_, err = w.svc.Members(ctx, admin)
	wantCode(t, err, "owner_required")
	_, err = w.svc.Act(ctx, admin, owner.UserID, "disable", "")
	wantCode(t, err, "owner_required")
	_, err = w.svc.Act(ctx, owner, owner.UserID, "remove", "")
	wantCode(t, err, "owner_protected")

	// Disable signs the admin out at once; enable lets them sign in again.
	if _, err := w.svc.Act(ctx, owner, admin.UserID, "disable", ""); err != nil {
		t.Fatal(err)
	}
	_, err = w.svc.Authenticate(ctx, out.Token)
	wantCode(t, err, "unauthenticated")
	_, err = w.svc.Login(ctx, "admin@example.com", "the admin password", "")
	wantCode(t, err, "account_disabled")
	if _, err := w.svc.Act(ctx, owner, admin.UserID, "enable", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Login(ctx, "admin@example.com", "the admin password", ""); err != nil {
		t.Fatal(err)
	}

	// Reset: old password stops working; a new setup link is issued.
	reset, err := w.svc.Reset(ctx, owner, admin.UserID, "")
	if err != nil || reset.SetupToken == "" || reset.Member.Status != "invited" {
		t.Fatalf("reset %+v %v", reset, err)
	}
	_, err = w.svc.Login(ctx, "admin@example.com", "the admin password", "")
	wantCode(t, err, "invalid_credentials")

	// Remove: gone from the list and cannot sign in.
	if _, err := w.svc.Act(ctx, owner, admin.UserID, "remove", ""); err != nil {
		t.Fatal(err)
	}
	ms, _ := w.svc.Members(ctx, owner)
	if len(ms) != 1 || ms[0].Role != RoleOwner {
		t.Fatalf("members %+v", ms)
	}
	_, err = w.svc.SetupStart(ctx, reset.SetupToken)
	wantCode(t, err, "setup_link_invalid")
}

func TestNotConfigured(t *testing.T) {
	_, err := NewService(Deps{}).Login(context.Background(), "a@b.c", "x", "")
	wantCode(t, err, "staff_not_configured")
}

// The gate: /v1/admin/* only ever goes to the staff middleware.
func TestGateSplitsByPath(t *testing.T) {
	var hit string
	mark := func(name string) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit = name; next.ServeHTTP(w, r) })
		}
	}
	h := Gate(mark("app"), mark("staff"))(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for path, want := range map[string]string{
		"/v1/admin/me": "staff", "/v1/admin/reels/queue": "staff",
		"/v1/me": "app", "/v1/profiles/x": "app", "/v1/administrator": "app",
	} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
		if hit != want {
			t.Errorf("%s went to %s, want %s", path, hit, want)
		}
	}
}
