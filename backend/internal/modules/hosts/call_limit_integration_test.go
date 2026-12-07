//go:build integration

package hosts_test

import (
	"context"
	"testing"

	"dashuri/backend/internal/adapters/postgres"
	"dashuri/backend/internal/modules/discovery"
	"dashuri/backend/internal/modules/economy"
	"dashuri/backend/internal/modules/hosts"
	"dashuri/backend/internal/platform/db"
	"dashuri/backend/internal/testsupport/callstest"
	"dashuri/backend/internal/testsupport/pgtest"
)

// Founder decision 7 Dec 2026: an unverified host takes only a few calls.
func TestUnverifiedHostCallLimit(t *testing.T) {
	api, admin := pgtest.Pools(t)
	ctx := context.Background()
	svc := hosts.NewService(hosts.Deps{Rules: economy.Founder(), UnverifiedCallLimit: 2,
		Repo: postgres.HostsRepo{Pool: api, Tx: db.TxManager{Pool: api}}})
	disc := discovery.NewService(discovery.Deps{Rules: economy.Founder(),
		Repo: postgres.DiscoveryRepo{Pool: api, UnverifiedCallLimit: 2}})
	u := pgtest.NewUser(t, admin, true)
	p := callstest.Principal(u)
	viewer := callstest.Principal(pgtest.NewUser(t, admin, true))
	if _, err := admin.Exec(ctx, `insert into identity.profiles (user_id, display_name) values ($1, 'Asha')
		on conflict (user_id) do nothing`, u); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ApplyAsHost(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartKyc(ctx, p); err != nil {
		t.Fatal(err)
	}
	st, err := svc.SetAvailability(ctx, p, hosts.SetAvailabilityRequest{IsAvailable: true})
	if err != nil || st.UnverifiedCallsLeft == nil || *st.UnverifiedCallsLeft != 2 {
		t.Fatalf("%+v %v", st, err)
	}
	call := func(connected bool) {
		t.Helper()
		caller := pgtest.NewUser(t, admin, true)
		if _, err := admin.Exec(ctx, `insert into calls.calls (id, caller_id, receiver_id, phase, rate_per_minute, provider_call_id, rule_set_version, connected_at)
			select gen_random_uuid(), $1, $2, 'ended', 500, gen_random_uuid()::text, version, case when $3 then now() end
			from economy.rule_sets limit 1`, caller, u, connected); err != nil {
			t.Fatal(err)
		}
	}
	listed := func() bool {
		_, err := disc.GetHost(ctx, viewer, u)
		return err == nil
	}
	call(true)
	call(false) // a missed call does not count
	if st, _ = svc.GetHostStatus(ctx, p); *st.UnverifiedCallsLeft != 1 || !listed() {
		t.Fatalf("after one call: %d listed=%v", *st.UnverifiedCallsLeft, listed())
	}
	call(true)
	if st, _ = svc.GetHostStatus(ctx, p); *st.UnverifiedCallsLeft != 0 || listed() {
		t.Fatalf("at the limit: %d listed=%v", *st.UnverifiedCallsLeft, listed())
	}
	if _, err := svc.SetAvailability(ctx, p, hosts.SetAvailabilityRequest{IsAvailable: true}); callstest.Rule(err) != "unverified_call_limit" {
		t.Fatalf("go online at the limit: %v", err)
	}
	if _, err := svc.SetAvailability(ctx, p, hosts.SetAvailabilityRequest{IsAvailable: false}); err != nil {
		t.Fatalf("going offline must work: %v", err)
	}
	if _, err := admin.Exec(ctx, `update hosting.hosts set verification_status = 'verified' where user_id = $1`, u); err != nil {
		t.Fatal(err)
	}
	st, err = svc.SetAvailability(ctx, p, hosts.SetAvailabilityRequest{IsAvailable: true})
	if err != nil || st.UnverifiedCallsLeft != nil || !listed() {
		t.Fatalf("verified: %+v %v", st, err)
	}
}
