// Package staff is Dashuri Admin sign-in and staff management (8 Dec 2026).
//
// Staff accounts are strictly separate from app accounts: they sign in with
// email, password and an authenticator-app code, and get an opaque session
// token that only /v1/admin/* accepts. App (Supabase) tokens are refused on
// /v1/admin/*, and staff tokens are refused everywhere else.
//
// Roles: the owner can do everything and manage staff; an admin can do
// everything except manage staff.
package staff

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"dashuri/backend/internal/platform/apperr"
	"dashuri/backend/internal/platform/auth"
)

const (
	RoleOwner = "owner"
	RoleAdmin = "admin"

	SessionTTL   = 12 * time.Hour
	ChallengeTTL = 5 * time.Minute
	SetupTTL     = 72 * time.Hour
	MaxFailures  = 5
	LockFor      = 15 * time.Minute
	MinPassword  = 12
	MaxPassword  = 128
)

var ErrNotFound = errors.New("staff: not found")

// Member is a staff.members row.
type Member struct {
	ID             string
	Email          string
	Name           string
	Role           string
	Status         string // invited, active, disabled, removed
	PasswordHash   string
	TOTPSecret     []byte
	TOTPPending    []byte
	TOTPLastStep   int64
	SetupExpiresAt *time.Time
	FailedAttempts int
	LockedUntil    *time.Time
	LastSignInAt   *time.Time
	CreatedAt      time.Time
}

// Session is a staff.sessions row (kind challenge or session).
type Session struct {
	ID         string
	MemberID   string
	Kind       string
	TokenHash  string
	Attempts   int
	UserAgent  string
	ExpiresAt  time.Time
	LastSeenAt *time.Time
}

// Event is an append-only staff.events row.
type Event struct {
	MemberID string
	ActorID  string
	Action   string
	Detail   map[string]any
	IP       string
}

// Repo is the staff store.
type Repo interface {
	MemberByEmail(ctx context.Context, email string) (Member, error)
	MemberByID(ctx context.Context, id string) (Member, error)
	MemberBySetupToken(ctx context.Context, hash string) (Member, error)
	Members(ctx context.Context) ([]Member, error)
	CreateMember(ctx context.Context, email, name, role, setupHash string, setupExpires time.Time, invitedBy string) (string, error)
	RecordFailure(ctx context.Context, id string, lockUntil time.Time, maxFailures int) error
	RecordSignIn(ctx context.Context, id string, step int64) error
	SetPendingTOTP(ctx context.Context, id string, sealed []byte) error
	CompleteSetup(ctx context.Context, id, passwordHash string, sealed []byte, step int64) error
	SetStatus(ctx context.Context, id, status string) error
	ResetMember(ctx context.Context, id, setupHash string, setupExpires time.Time) error
	CreateSession(ctx context.Context, s Session) error
	SessionByToken(ctx context.Context, hash, kind string, now time.Time) (Session, error)
	BumpAttempts(ctx context.Context, sessionID string) error
	TouchSession(ctx context.Context, id string, now time.Time) error
	RevokeSession(ctx context.Context, id string) error
	RevokeAll(ctx context.Context, memberID string) error
	AddEvent(ctx context.Context, e Event) error
}

// Deps are the service dependencies. Repo or Sealer nil: every endpoint
// answers 503 staff_not_configured.
type Deps struct {
	Repo   Repo
	Sealer *Sealer
	Now    func() time.Time
}

type Service struct{ d Deps }

func NewService(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Service{d: d}
}

func (s *Service) ready() error {
	if s.d.Repo == nil || s.d.Sealer == nil {
		return apperr.Unavailable("staff_not_configured", "Dashuri Admin sign-in is not configured on this server")
	}
	return nil
}

// ---------------------------------------------------------------- DTOs

type Challenge struct {
	Challenge string    `json:"challenge"`
	ExpiresAt time.Time `json:"expires_at"`
}

type SessionOut struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

type SetupInfo struct {
	Email      string `json:"email"`
	Name       string `json:"name"`
	Role       string `json:"role"`
	Secret     string `json:"secret"`
	OtpauthURI string `json:"otpauth_uri"`
}

type MemberOut struct {
	Id             string     `json:"id"`
	Email          string     `json:"email"`
	Name           string     `json:"name"`
	Role           string     `json:"role"`
	Status         string     `json:"status"`
	LastSignInAt   *time.Time `json:"last_sign_in_at"`
	SetupExpiresAt *time.Time `json:"setup_expires_at"`
	Locked         bool       `json:"locked"`
	CreatedAt      time.Time  `json:"created_at"`
}

type InviteOut struct {
	Member     MemberOut `json:"member"`
	SetupToken string    `json:"setup_token"`
	ExpiresAt  time.Time `json:"setup_expires_at"`
}

func (s *Service) out(m Member) MemberOut {
	o := MemberOut{Id: m.ID, Email: m.Email, Name: m.Name, Role: m.Role, Status: m.Status,
		LastSignInAt: m.LastSignInAt, CreatedAt: m.CreatedAt,
		Locked: m.LockedUntil != nil && m.LockedUntil.After(s.d.Now())}
	if m.Status == "invited" {
		o.SetupExpiresAt = m.SetupExpiresAt
	}
	return o
}

// ---------------------------------------------------------------- errors

func badCredentials() error {
	return apperr.Forbidden("invalid_credentials", "The email or password is wrong.")
}

func badCode() error {
	return apperr.Forbidden("invalid_code", "That code is wrong or has expired. Use the newest code in your authenticator app.")
}

func locked(until time.Time, now time.Time) error {
	mins := int(until.Sub(now).Minutes()) + 1
	return apperr.Forbidden("locked", fmt.Sprintf("Too many wrong attempts. Try again in %d minutes.", mins))
}

func badSetup() error {
	return apperr.Forbidden("setup_link_invalid", "This setup link is invalid or has expired. Ask the owner for a new one.")
}

// ---------------------------------------------------------------- sign-in

// Login checks email and password and returns a short-lived challenge;
// the session is only issued once the authenticator code is right.
func (s *Service) Login(ctx context.Context, email, password, ip string) (Challenge, error) {
	if err := s.ready(); err != nil {
		return Challenge{}, err
	}
	now := s.d.Now()
	m, err := s.d.Repo.MemberByEmail(ctx, normEmail(email))
	if errors.Is(err, ErrNotFound) {
		checkPassword(dummyHash, password)
		return Challenge{}, badCredentials()
	}
	if err != nil {
		return Challenge{}, apperr.Internal(err)
	}
	if m.LockedUntil != nil && m.LockedUntil.After(now) {
		return Challenge{}, locked(*m.LockedUntil, now)
	}
	if m.PasswordHash == "" || !checkPassword(m.PasswordHash, password) {
		if m.PasswordHash != "" {
			_ = s.d.Repo.RecordFailure(ctx, m.ID, now.Add(LockFor), MaxFailures)
			_ = s.d.Repo.AddEvent(ctx, Event{MemberID: m.ID, Action: "sign_in_failed", Detail: map[string]any{"step": "password"}, IP: ip})
		} else {
			checkPassword(dummyHash, password)
		}
		return Challenge{}, badCredentials()
	}
	switch m.Status {
	case "active":
	case "disabled":
		return Challenge{}, apperr.Forbidden("account_disabled", "This admin account is disabled. Ask the owner.")
	default:
		return Challenge{}, badCredentials()
	}
	token, hash, err := newToken()
	if err != nil {
		return Challenge{}, apperr.Internal(err)
	}
	exp := now.Add(ChallengeTTL)
	if err := s.d.Repo.CreateSession(ctx, Session{MemberID: m.ID, Kind: "challenge", TokenHash: hash, ExpiresAt: exp}); err != nil {
		return Challenge{}, apperr.Internal(err)
	}
	return Challenge{Challenge: token, ExpiresAt: exp}, nil
}

// VerifyCode completes sign-in with the authenticator code.
func (s *Service) VerifyCode(ctx context.Context, challenge, code, ip, ua string) (SessionOut, error) {
	if err := s.ready(); err != nil {
		return SessionOut{}, err
	}
	now := s.d.Now()
	ch, err := s.d.Repo.SessionByToken(ctx, tokenHash(challenge), "challenge", now)
	if errors.Is(err, ErrNotFound) {
		return SessionOut{}, apperr.Forbidden("challenge_expired", "Sign-in took too long. Enter your email and password again.")
	}
	if err != nil {
		return SessionOut{}, apperr.Internal(err)
	}
	m, err := s.d.Repo.MemberByID(ctx, ch.MemberID)
	if err != nil {
		return SessionOut{}, apperr.Internal(err)
	}
	if m.Status != "active" {
		_ = s.d.Repo.RevokeSession(ctx, ch.ID)
		return SessionOut{}, badCredentials()
	}
	if m.LockedUntil != nil && m.LockedUntil.After(now) {
		_ = s.d.Repo.RevokeSession(ctx, ch.ID)
		return SessionOut{}, locked(*m.LockedUntil, now)
	}
	secret, err := s.d.Sealer.open(m.TOTPSecret)
	if err != nil {
		return SessionOut{}, apperr.Internal(err)
	}
	step, ok := checkTOTP(secret, code, now, m.TOTPLastStep)
	if !ok {
		_ = s.d.Repo.BumpAttempts(ctx, ch.ID)
		_ = s.d.Repo.RecordFailure(ctx, m.ID, now.Add(LockFor), MaxFailures)
		_ = s.d.Repo.AddEvent(ctx, Event{MemberID: m.ID, Action: "sign_in_failed", Detail: map[string]any{"step": "code"}, IP: ip})
		if ch.Attempts+1 >= MaxFailures {
			_ = s.d.Repo.RevokeSession(ctx, ch.ID)
		}
		return SessionOut{}, badCode()
	}
	_ = s.d.Repo.RevokeSession(ctx, ch.ID)
	if err := s.d.Repo.RecordSignIn(ctx, m.ID, step); err != nil {
		return SessionOut{}, apperr.Internal(err)
	}
	_ = s.d.Repo.AddEvent(ctx, Event{MemberID: m.ID, Action: "signed_in", IP: ip})
	return s.newSession(ctx, m.ID, ua)
}

func (s *Service) newSession(ctx context.Context, memberID, ua string) (SessionOut, error) {
	token, hash, err := newToken()
	if err != nil {
		return SessionOut{}, apperr.Internal(err)
	}
	exp := s.d.Now().Add(SessionTTL)
	if len(ua) > 300 {
		ua = ua[:300]
	}
	if err := s.d.Repo.CreateSession(ctx, Session{MemberID: memberID, Kind: "session", TokenHash: hash, UserAgent: ua, ExpiresAt: exp}); err != nil {
		return SessionOut{}, apperr.Internal(err)
	}
	return SessionOut{Token: token, ExpiresAt: exp}, nil
}

// Authenticate turns a session token into a principal for /v1/admin/*.
func (s *Service) Authenticate(ctx context.Context, token string) (auth.Principal, error) {
	if err := s.ready(); err != nil {
		return auth.Principal{}, err
	}
	now := s.d.Now()
	ses, err := s.d.Repo.SessionByToken(ctx, tokenHash(token), "session", now)
	if errors.Is(err, ErrNotFound) {
		return auth.Principal{}, apperr.Unauthenticated("invalid or expired admin session")
	}
	if err != nil {
		return auth.Principal{}, apperr.Internal(err)
	}
	m, err := s.d.Repo.MemberByID(ctx, ses.MemberID)
	if err != nil {
		return auth.Principal{}, apperr.Internal(err)
	}
	if m.Status != "active" {
		_ = s.d.Repo.RevokeSession(ctx, ses.ID)
		return auth.Principal{}, apperr.Unauthenticated("admin account is not active")
	}
	if ses.LastSeenAt == nil || now.Sub(*ses.LastSeenAt) > time.Minute {
		_ = s.d.Repo.TouchSession(ctx, ses.ID, now)
	}
	return auth.Principal{
		UserID:      m.ID,
		Roles:       []auth.Role{auth.RoleAdmin, auth.RoleModerator, auth.RoleFinance},
		Status:      "active",
		AgeEligible: true,
		Staff:       &auth.Staff{Role: m.Role, Name: m.Name, Email: m.Email},
	}, nil
}

// Logout revokes the caller's session.
func (s *Service) Logout(ctx context.Context, token string) error {
	if err := s.ready(); err != nil {
		return err
	}
	ses, err := s.d.Repo.SessionByToken(ctx, tokenHash(token), "session", s.d.Now())
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return apperr.Internal(err)
	}
	return s.d.Repo.RevokeSession(ctx, ses.ID)
}

// ---------------------------------------------------------------- first-time setup

func (s *Service) setupMember(ctx context.Context, token string) (Member, error) {
	if token == "" {
		return Member{}, badSetup()
	}
	m, err := s.d.Repo.MemberBySetupToken(ctx, tokenHash(token))
	if errors.Is(err, ErrNotFound) {
		return Member{}, badSetup()
	}
	if err != nil {
		return Member{}, apperr.Internal(err)
	}
	if m.Status != "invited" || m.SetupExpiresAt == nil || !m.SetupExpiresAt.After(s.d.Now()) {
		return Member{}, badSetup()
	}
	return m, nil
}

// SetupStart opens a setup link: a fresh authenticator secret is created
// (shown as a QR code) and kept pending until a code proves it.
func (s *Service) SetupStart(ctx context.Context, token string) (SetupInfo, error) {
	if err := s.ready(); err != nil {
		return SetupInfo{}, err
	}
	m, err := s.setupMember(ctx, token)
	if err != nil {
		return SetupInfo{}, err
	}
	secret, err := newTOTPSecret()
	if err != nil {
		return SetupInfo{}, apperr.Internal(err)
	}
	sealed, err := s.d.Sealer.seal(secret)
	if err != nil {
		return SetupInfo{}, apperr.Internal(err)
	}
	if err := s.d.Repo.SetPendingTOTP(ctx, m.ID, sealed); err != nil {
		return SetupInfo{}, apperr.Internal(err)
	}
	return SetupInfo{Email: m.Email, Name: m.Name, Role: m.Role, Secret: b32.EncodeToString(secret),
		OtpauthURI: otpauthURI(secret, m.Email)}, nil
}

func validatePassword(pw, email string) error {
	n := utf8.RuneCountInString(pw)
	switch {
	case n < MinPassword:
		return apperr.Validation(map[string]string{"password": "too_short"})
	case n > MaxPassword:
		return apperr.Validation(map[string]string{"password": "too_long"})
	case strings.EqualFold(pw, email):
		return apperr.Validation(map[string]string{"password": "same_as_email"})
	}
	return nil
}

// SetupComplete sets the password and turns on the authenticator, then
// signs the member in.
func (s *Service) SetupComplete(ctx context.Context, token, password, code, ip, ua string) (SessionOut, error) {
	if err := s.ready(); err != nil {
		return SessionOut{}, err
	}
	m, err := s.setupMember(ctx, token)
	if err != nil {
		return SessionOut{}, err
	}
	if err := validatePassword(password, m.Email); err != nil {
		return SessionOut{}, err
	}
	if len(m.TOTPPending) == 0 {
		return SessionOut{}, badSetup()
	}
	secret, err := s.d.Sealer.open(m.TOTPPending)
	if err != nil {
		return SessionOut{}, apperr.Internal(err)
	}
	step, ok := checkTOTP(secret, code, s.d.Now(), 0)
	if !ok {
		return SessionOut{}, badCode()
	}
	hash, err := hashPassword(password)
	if err != nil {
		return SessionOut{}, apperr.Internal(err)
	}
	if err := s.d.Repo.CompleteSetup(ctx, m.ID, hash, m.TOTPPending, step); err != nil {
		return SessionOut{}, apperr.Internal(err)
	}
	_ = s.d.Repo.AddEvent(ctx, Event{MemberID: m.ID, Action: "setup_completed", IP: ip})
	return s.newSession(ctx, m.ID, ua)
}

// ---------------------------------------------------------------- owner tools

func requireOwner(p auth.Principal) error {
	if !p.IsOwner() {
		return apperr.Forbidden("owner_required", "Only the owner can manage admins.")
	}
	return nil
}

func (s *Service) Members(ctx context.Context, p auth.Principal) ([]MemberOut, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := requireOwner(p); err != nil {
		return nil, err
	}
	ms, err := s.d.Repo.Members(ctx)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	out := make([]MemberOut, 0, len(ms))
	for _, m := range ms {
		out = append(out, s.out(m))
	}
	return out, nil
}

func normEmail(e string) string { return strings.ToLower(strings.TrimSpace(e)) }

// Invite adds an admin and returns a one-time setup token (shown once).
func (s *Service) Invite(ctx context.Context, p auth.Principal, email, name, ip string) (InviteOut, error) {
	if err := s.ready(); err != nil {
		return InviteOut{}, err
	}
	if err := requireOwner(p); err != nil {
		return InviteOut{}, err
	}
	email, name = normEmail(email), strings.TrimSpace(name)
	fields := map[string]string{}
	if a, err := mail.ParseAddress(email); err != nil || a.Address != email {
		fields["email"] = "invalid"
	}
	if n := utf8.RuneCountInString(name); n < 1 || n > 60 {
		fields["name"] = "invalid"
	}
	if len(fields) > 0 {
		return InviteOut{}, apperr.Validation(fields)
	}
	if _, err := s.d.Repo.MemberByEmail(ctx, email); err == nil {
		return InviteOut{}, apperr.Conflict("email_taken", "An admin with this email already exists.")
	} else if !errors.Is(err, ErrNotFound) {
		return InviteOut{}, apperr.Internal(err)
	}
	token, hash, err := newToken()
	if err != nil {
		return InviteOut{}, apperr.Internal(err)
	}
	exp := s.d.Now().Add(SetupTTL)
	id, err := s.d.Repo.CreateMember(ctx, email, name, RoleAdmin, hash, exp, p.UserID)
	if err != nil {
		return InviteOut{}, apperr.Internal(err)
	}
	_ = s.d.Repo.AddEvent(ctx, Event{MemberID: id, ActorID: p.UserID, Action: "invited", Detail: map[string]any{"email": email}, IP: ip})
	m, err := s.d.Repo.MemberByID(ctx, id)
	if err != nil {
		return InviteOut{}, apperr.Internal(err)
	}
	return InviteOut{Member: s.out(m), SetupToken: token, ExpiresAt: exp}, nil
}

func (s *Service) target(ctx context.Context, p auth.Principal, id string) (Member, error) {
	if err := s.ready(); err != nil {
		return Member{}, err
	}
	if err := requireOwner(p); err != nil {
		return Member{}, err
	}
	m, err := s.d.Repo.MemberByID(ctx, id)
	if errors.Is(err, ErrNotFound) || (err == nil && m.Status == "removed") {
		return Member{}, apperr.NotFound("staff member")
	}
	if err != nil {
		return Member{}, apperr.Internal(err)
	}
	if m.ID == p.UserID || m.Role == RoleOwner {
		return Member{}, apperr.Forbidden("owner_protected", "The owner account cannot be changed here.")
	}
	return m, nil
}

// Act applies an owner action to an admin: disable, enable or remove.
func (s *Service) Act(ctx context.Context, p auth.Principal, id, action, ip string) (MemberOut, error) {
	m, err := s.target(ctx, p, id)
	if err != nil {
		return MemberOut{}, err
	}
	var status string
	switch action {
	case "disable":
		if m.Status != "active" {
			return MemberOut{}, apperr.Conflict("member_state", "Only an active admin can be disabled.")
		}
		status = "disabled"
	case "enable":
		if m.Status != "disabled" {
			return MemberOut{}, apperr.Conflict("member_state", "Only a disabled admin can be enabled.")
		}
		status = "active"
	case "remove":
		status = "removed"
	default:
		return MemberOut{}, apperr.Validation(map[string]string{"action": "invalid"})
	}
	if err := s.d.Repo.SetStatus(ctx, m.ID, status); err != nil {
		return MemberOut{}, apperr.Internal(err)
	}
	if status != "active" {
		if err := s.d.Repo.RevokeAll(ctx, m.ID); err != nil {
			return MemberOut{}, apperr.Internal(err)
		}
	}
	_ = s.d.Repo.AddEvent(ctx, Event{MemberID: m.ID, ActorID: p.UserID, Action: action + "d", IP: ip})
	m.Status = status
	return s.out(m), nil
}

// Reset clears an admin's password and authenticator, signs them out
// everywhere and returns a new setup token (shown once).
func (s *Service) Reset(ctx context.Context, p auth.Principal, id, ip string) (InviteOut, error) {
	m, err := s.target(ctx, p, id)
	if err != nil {
		return InviteOut{}, err
	}
	token, hash, err := newToken()
	if err != nil {
		return InviteOut{}, apperr.Internal(err)
	}
	exp := s.d.Now().Add(SetupTTL)
	if err := s.d.Repo.ResetMember(ctx, m.ID, hash, exp); err != nil {
		return InviteOut{}, apperr.Internal(err)
	}
	if err := s.d.Repo.RevokeAll(ctx, m.ID); err != nil {
		return InviteOut{}, apperr.Internal(err)
	}
	_ = s.d.Repo.AddEvent(ctx, Event{MemberID: m.ID, ActorID: p.UserID, Action: "reset", IP: ip})
	m.Status, m.SetupExpiresAt, m.LockedUntil = "invited", &exp, nil
	return InviteOut{Member: s.out(m), SetupToken: token, ExpiresAt: exp}, nil
}

// NewSetupToken is for the owner bootstrap command: a fresh token and its
// hash, valid for SetupTTL.
func NewSetupToken() (token, hash string, err error) { return newToken() }
