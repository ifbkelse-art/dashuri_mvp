//go:build integration

// Package identitytest holds fixtures for the BE-identity integration tests
// (profiles, hosts, calls, Bean balances). Fixtures use the admin pool.
package identitytest

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"dashuri/backend/internal/adapters/postgres"
	"dashuri/backend/internal/modules/economy"
	"dashuri/backend/internal/modules/ledger"
	"dashuri/backend/internal/platform/auth"
	"dashuri/backend/internal/testsupport/pgtest"
)

// Principal builds an active, age-eligible caller.
func Principal(userID string) auth.Principal {
	return auth.Principal{UserID: userID, Roles: []auth.Role{auth.RoleCustomer}, Status: "active", AgeEligible: true}
}

func exec(t *testing.T, admin *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := admin.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("fixture: %v\n%s", err, sql)
	}
}

// Profile creates a profile.
func Profile(t *testing.T, admin *pgxpool.Pool, userID, name string, languages []string, cityID *string) {
	t.Helper()
	if languages == nil {
		languages = []string{}
	}
	exec(t, admin, `insert into identity.profiles (user_id, display_name, languages, city_id, gender) values ($1, $2, $3, $4, 'woman')`,
		userID, name, languages, cityID)
}

// Host makes the user an approved host. online sets is_available with a
// fresh heartbeat.
// The host is made eligible for rate under the 2026-11-23 pricing rules
// (EligibleForRate).
func Host(t *testing.T, admin *pgxpool.Pool, userID string, rate int64, online bool) {
	t.Helper()
	exec(t, admin, `insert into hosting.hosts (user_id, state, kyc_state, rate_per_minute, is_available, last_heartbeat_at, approved_at,
		verification_status, verified_at)
		values ($1, 'approved', 'approved', $2::bigint, $3, case when $3 then now() end, now(),
		        case when $2::bigint > 3000 then 'verified' else 'not_applied' end, case when $2::bigint > 3000 then now() end)`, userID, rate, online)
	EligibleForRate(t, admin, userID, rate)
}

// EligibleForRate gives a host the XP of the lowest level whose ceiling
// (level × 1,000) covers rate, so fixtures priced above 1,000 D/min stay
// valid under the pricing rules (call creation would otherwise cap them).
// Rates above 3,000 also need verification_status = 'verified' on the row.
func EligibleForRate(t *testing.T, admin *pgxpool.Pool, userID string, rate int64) {
	t.Helper()
	r := economy.Founder()
	level := int((rate + r.LevelRateStep - 1) / r.LevelRateStep)
	if level <= 1 {
		return
	}
	XP(t, admin, userID, r.XPThresholds[level-1])
}

// Block inserts a block.
func Block(t *testing.T, admin *pgxpool.Pool, blocker, blocked string) {
	t.Helper()
	exec(t, admin, `insert into safety.blocks (blocker_id, blocked_id) values ($1, $2)`, blocker, blocked)
}

// Call inserts a call in the given phase. endedAgo applies to terminal phases.
func Call(t *testing.T, admin *pgxpool.Pool, caller, receiver, phase string, billedSeconds int64, endedAgo time.Duration) string {
	t.Helper()
	var id string
	err := admin.QueryRow(context.Background(), `
		insert into calls.calls (caller_id, receiver_id, phase, rate_per_minute, rule_set_version, billed_seconds,
		                         created_at, ended_at)
		values ($1, $2, $3, 500, (select version from economy.rule_sets order by effective_from limit 1), $4,
		        now() - make_interval(secs => $5) - interval '5 minutes',
		        case when $3 in ('ended','declined','missed','failed') then now() - make_interval(secs => $5) end)
		returning id`, caller, receiver, phase, billedSeconds, endedAgo.Seconds()).Scan(&id)
	if err != nil {
		t.Fatalf("fixture call: %v", err)
	}
	return id
}

// Beans credits held Beans through real, balanced ledger entries (a paid
// call, see HeldBeans), so the ledger stays reconcilable for other tests.
func Beans(t *testing.T, admin *pgxpool.Pool, userID string, amount int64) {
	t.Helper()
	HeldBeans(t, admin, userID, amount, time.Now())
}

// HeldBeans gives hostID `beans` held Beans the way a paid call does: a fixture
// customer buys Diamonds, then a call settlement moves them to consumption and
// credits the host's hold. Returns the settlement entry id (the Bean source).
func HeldBeans(t *testing.T, admin *pgxpool.Pool, hostID string, beans int64, at time.Time) string {
	t.Helper()
	ctx := context.Background()
	store := postgres.LedgerStore{Pool: admin}
	rules := economy.Founder().Version
	customer := pgtest.NewUser(t, admin, true)
	callID := newID()
	if _, _, err := store.Post(ctx, ledger.PurchaseCredit(customer, newID(), "fixture:"+callID, beans, rules, at)); err != nil {
		t.Fatalf("fixture diamonds: %v", err)
	}
	e, err := ledger.CallSettlement(ledger.CallCharge{
		CallID: callID, CustomerID: customer, HostID: hostID,
		FromPurchased: beans, HostBeans: beans, RuleSetVersion: rules, At: at,
	})
	if err != nil {
		t.Fatalf("fixture settlement: %v", err)
	}
	id, _, err := store.Post(ctx, e)
	if err != nil {
		t.Fatalf("fixture beans: %v", err)
	}
	return id
}

func newID() string { return pgtest.UUID() }

// XP adds an XP event.
func XP(t *testing.T, admin *pgxpool.Pool, userID string, xp int64) {
	t.Helper()
	exec(t, admin, `insert into ledger.xp_events (user_id, source_type, source_id, xp_delta) values ($1, 'purchase', gen_random_uuid()::text, $2)`, userID, xp)
}
