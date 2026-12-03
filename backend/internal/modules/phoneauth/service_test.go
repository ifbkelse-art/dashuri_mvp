package phoneauth

import (
	"context"
	"errors"
	"testing"
	"time"

	"dashuri/backend/internal/platform/apperr"
)

// memAllowance is an in-memory AllowanceStore.
type memAllowance struct {
	counts map[string]int
	err    error
}

func (m *memAllowance) Take(_ context.Context, hash string, day time.Time, limit int) (int, bool, error) {
	if m.err != nil {
		return 0, false, m.err
	}
	k := hash + "|" + day.Format("2006-01-02")
	if m.counts[k] >= limit {
		return 0, false, nil
	}
	m.counts[k]++
	return limit - m.counts[k], true, nil
}

func (m *memAllowance) Peek(_ context.Context, hash string, day time.Time, limit int) (int, error) {
	if m.err != nil {
		return 0, m.err
	}
	return max(limit-m.counts[hash+"|"+day.Format("2006-01-02")], 0), nil
}

type fakeTokens struct {
	phone string
	err   error
}

func (f fakeTokens) PhoneFromIDToken(context.Context, string) (string, error) { return f.phone, f.err }

type fakeSessions struct {
	phones []string
	err    error
}

func (f *fakeSessions) SessionForPhone(_ context.Context, e164 string) (Session, error) {
	f.phones = append(f.phones, e164)
	if f.err != nil {
		return Session{}, f.err
	}
	return Session{AccessToken: "at", RefreshToken: "rt", TokenType: "bearer", ExpiresIn: 3600}, nil
}

type denyAll struct{}

func (denyAll) Allow(string) bool { return false }

func code(err error) string {
	if e := apperr.As(err); e != nil {
		return e.Code
	}
	return ""
}

func TestNormalizePhone(t *testing.T) {
	for in, want := range map[string]string{
		"9876543210": "+919876543210", "+91 98765-43210": "+919876543210", "919876543210": "+919876543210",
		"1234567890": "", "+14155550100": "", "98765": "", "": "",
	} {
		got, ok := NormalizePhone(in)
		if ok != (want != "") || got != want {
			t.Errorf("NormalizePhone(%q) = %q,%v want %q", in, got, ok, want)
		}
	}
}

func TestDailyLimitPerNumber(t *testing.T) {
	now := time.Date(2026, 12, 1, 23, 0, 0, 0, time.UTC) // 04:30 on 2 Dec in IST
	store := &memAllowance{counts: map[string]int{}}
	svc := NewService(Deps{Allowance: store, Now: func() time.Time { return now }}) // default limit 3
	ctx := context.Background()
	for i, want := range []int{2, 1, 0} {
		res, err := svc.Allowance(ctx, "9876543210", "ip")
		if err != nil || !res.Allowed || res.RemainingToday != want || res.DailyLimit != 3 {
			t.Fatalf("send %d: %+v %v", i+1, res, err)
		}
	}
	if _, err := svc.Allowance(ctx, "+919876543210", "ip"); code(err) != "otp_daily_limit" {
		t.Fatalf("4th send: %v", err)
	}
	// Another number has its own allowance.
	if res, err := svc.Allowance(ctx, "9123456789", "ip"); err != nil || res.RemainingToday != 2 {
		t.Fatalf("other number: %+v %v", res, err)
	}
	// The day is counted in IST: 23:00 UTC on 1 Dec is already 2 Dec.
	if _, ok := store.counts[PhoneHash("+919876543210")+"|2026-12-02"]; !ok {
		t.Fatalf("expected IST day key, got %v", store.counts)
	}
	// Next IST day resets.
	now = now.Add(24 * time.Hour)
	if res, err := svc.Allowance(ctx, "9876543210", "ip"); err != nil || res.RemainingToday != 2 {
		t.Fatalf("next day: %+v %v", res, err)
	}
}

func TestAllowanceEdges(t *testing.T) {
	ctx := context.Background()
	store := &memAllowance{counts: map[string]int{}}
	svc := NewService(Deps{Allowance: store, DailyLimit: 1, Unlimited: map[string]bool{"+919999999999": true}})
	for range 5 {
		if res, err := svc.Allowance(ctx, "9999999999", "ip"); err != nil || !res.Allowed {
			t.Fatalf("unlimited test number: %+v %v", res, err)
		}
	}
	if len(store.counts) != 0 {
		t.Fatalf("test number was counted: %v", store.counts)
	}
	if _, err := svc.Allowance(ctx, "12345", "ip"); code(err) != "validation_failed" {
		t.Fatalf("invalid phone: %v", err)
	}
	if _, err := NewService(Deps{}).Allowance(ctx, "9876543210", "ip"); code(err) != "otp_not_configured" {
		t.Fatalf("not configured: %v", err)
	}
	if _, err := NewService(Deps{Allowance: store, PerIP: denyAll{}}).Allowance(ctx, "9876543210", "ip"); code(err) != "rate_limited" {
		t.Fatalf("per-IP: %v", err)
	}
	if _, err := NewService(Deps{Allowance: &memAllowance{err: errors.New("db down")}}).Allowance(ctx, "9876543210", "ip"); code(err) != "internal" {
		t.Fatalf("store error: %v", err)
	}
}

func TestSessionFromFirebase(t *testing.T) {
	ctx := context.Background()
	s := &fakeSessions{}
	svc := NewService(Deps{Tokens: fakeTokens{phone: "+919876543210"}, Sessions: s})
	sess, err := svc.SessionFromFirebase(ctx, "tok")
	if err != nil || sess.RefreshToken != "rt" || s.phones[0] != "+919876543210" {
		t.Fatalf("%+v %v %v", sess, err, s.phones)
	}
	cases := map[string]struct {
		svc  *Service
		tok  string
		want string
	}{
		"empty token":    {svc, "", "validation_failed"},
		"bad token":      {NewService(Deps{Tokens: fakeTokens{err: ErrInvalidToken}, Sessions: s}), "x", "unauthenticated"},
		"foreign number": {NewService(Deps{Tokens: fakeTokens{phone: "+14155550100"}, Sessions: s}), "x", "validation_failed"},
		"banned":         {NewService(Deps{Tokens: fakeTokens{phone: "+919876543210"}, Sessions: &fakeSessions{err: ErrUserBlocked}}), "x", "account_banned"},
		"supabase down":  {NewService(Deps{Tokens: fakeTokens{phone: "+919876543210"}, Sessions: &fakeSessions{err: errors.New("boom")}}), "x", "otp_session_unavailable"},
		"not configured": {NewService(Deps{}), "x", "otp_not_configured"},
	}
	for name, tc := range cases {
		if _, err := tc.svc.SessionFromFirebase(ctx, tc.tok); code(err) != tc.want {
			t.Errorf("%s: got %v want %s", name, err, tc.want)
		}
	}
}

// Checklist #17: once the Firebase hook is enforced, the hook counts every
// SMS and the app's allowance check only looks. Not enforced, the hook only
// looks. Unlimited (test) numbers always pass.
func TestBeforeSMSHook(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, ist)
	ctx := context.Background()

	t.Run("not enforced: hook looks, allowance counts", func(t *testing.T) {
		store := &memAllowance{counts: map[string]int{}}
		svc := NewService(Deps{Allowance: store, Now: func() time.Time { return now }})
		for range 5 {
			if err := svc.BeforeSMS(ctx, "9876543210"); err != nil {
				t.Fatalf("hook refused while not enforced: %v", err)
			}
		}
		if res, err := svc.Allowance(ctx, "9876543210", "ip"); err != nil || res.RemainingToday != 2 {
			t.Fatalf("allowance after hook calls: %+v %v (hook must not count)", res, err)
		}
	})

	t.Run("enforced: hook counts, allowance looks", func(t *testing.T) {
		store := &memAllowance{counts: map[string]int{}}
		svc := NewService(Deps{Allowance: store, HookEnforced: true, Now: func() time.Time { return now },
			Unlimited: map[string]bool{"+919999900099": true}})
		for i := range 3 {
			if res, err := svc.Allowance(ctx, "9876543210", "ip"); err != nil || res.RemainingToday != 3-i {
				t.Fatalf("allowance %d: %+v %v", i, res, err)
			}
			if err := svc.BeforeSMS(ctx, "+91 98765 43210"); err != nil {
				t.Fatalf("hook %d: %v", i, err)
			}
		}
		if err := svc.BeforeSMS(ctx, "9876543210"); code(err) != "otp_daily_limit" {
			t.Fatalf("4th SMS: %v, want otp_daily_limit", err)
		}
		if _, err := svc.Allowance(ctx, "9876543210", "ip"); code(err) != "otp_daily_limit" {
			t.Fatalf("allowance after limit: %v", err)
		}
		// Next day (IST) starts again.
		svc.d.Now = func() time.Time { return now.Add(24 * time.Hour) }
		if err := svc.BeforeSMS(ctx, "9876543210"); err != nil {
			t.Fatalf("next day: %v", err)
		}
		for range 5 {
			if err := svc.BeforeSMS(ctx, "+919999900099"); err != nil {
				t.Fatalf("unlimited test number: %v", err)
			}
		}
		if err := svc.BeforeSMS(ctx, "+14155550100"); err == nil {
			t.Fatal("non-Indian number accepted")
		}
	})
}
