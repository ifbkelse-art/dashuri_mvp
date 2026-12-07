//go:build integration

package hosts_test

import (
	"context"
	"testing"

	"dashuri/backend/internal/adapters/postgres"
	"dashuri/backend/internal/modules/economy"
	"dashuri/backend/internal/modules/hosts"
	"dashuri/backend/internal/platform/db"
	"dashuri/backend/internal/testsupport/callstest"
	"dashuri/backend/internal/testsupport/pgtest"
)

// Founder decision 7 Dec 2026: no approval to host. Accepting the agreement
// (the app then calls StartKyc) makes an adult a host at once.
func TestHostingNeedsNoApproval(t *testing.T) {
	api, admin := pgtest.Pools(t)
	ctx := context.Background()
	svc := hosts.NewService(hosts.Deps{Rules: economy.Founder(),
		Repo: postgres.HostsRepo{Pool: api, Tx: db.TxManager{Pool: api}}})
	u := pgtest.NewUser(t, admin, true)
	p := callstest.Principal(u)

	if _, err := svc.StartKyc(ctx, p); callstest.Rule(err) != "host_not_applied" {
		t.Fatalf("before applying: %v", err)
	}
	if _, err := svc.ApplyAsHost(ctx, p); err != nil {
		t.Fatal(err)
	}
	minor := p
	minor.AgeEligible = false
	if _, err := svc.StartKyc(ctx, minor); callstest.Rule(err) != "not_age_eligible" {
		t.Fatalf("age gate: %v", err)
	}
	if _, err := svc.StartKyc(ctx, p); err != nil {
		t.Fatal(err)
	}
	st, err := svc.GetHostStatus(ctx, p)
	if err != nil || st.State != "approved" || st.KycState == "approved" {
		t.Fatalf("approved without an ID check: %+v %v", st, err)
	}
	var isHost bool
	_ = api.QueryRow(ctx, `select 'host' = any(roles) from identity.accounts where id = $1`, u).Scan(&isHost)
	if !isHost {
		t.Fatal("host role not granted")
	}
	if _, err := svc.SetAvailability(ctx, p, hosts.SetAvailabilityRequest{IsAvailable: true}); err != nil {
		t.Fatalf("go online: %v", err)
	}

	// A staff rejection still stands.
	r := pgtest.NewUser(t, admin, true)
	rp := callstest.Principal(r)
	if _, err := svc.ApplyAsHost(ctx, rp); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `update hosting.hosts set kyc_state = 'rejected' where user_id = $1`, r); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartKyc(ctx, rp); callstest.Rule(err) != "kyc_rejected" {
		t.Fatalf("rejected host: %v", err)
	}
}
