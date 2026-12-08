//go:build integration

package discovery_test

import (
	"context"
	"testing"

	"dashuri/backend/internal/adapters/postgres"
	"dashuri/backend/internal/modules/discovery"
	"dashuri/backend/internal/modules/economy"
	"dashuri/backend/internal/platform/apperr"
	"dashuri/backend/internal/testsupport/identitytest"
	"dashuri/backend/internal/testsupport/pgtest"
)

func TestFavouriteHostsAndOnlineAlerts(t *testing.T) {
	api, admin := pgtest.Pools(t)
	ctx := context.Background()
	s := discovery.NewService(discovery.Deps{Repo: postgres.DiscoveryRepo{Pool: api}, Rules: economy.Founder()})

	me := pgtest.NewUser(t, admin, true)
	identitytest.Profile(t, admin, me, "Me", nil, nil)
	p := identitytest.Principal(me)
	host := func(name string, online bool) string {
		id := pgtest.NewUser(t, admin, true, "customer", "host")
		identitytest.Profile(t, admin, id, name, nil, nil)
		identitytest.Host(t, admin, id, 500, online)
		return id
	}
	online, offline, blocked := host("Online", true), host("Offline", false), host("Blocked", false)

	for _, id := range []string{online, offline, blocked} {
		if err := s.SaveFavourite(ctx, p, id, discovery.SaveFavouriteRequest{}); err != nil {
			t.Fatal(err)
		}
	}
	// Saving twice is fine; saving yourself or an unknown host is a 404.
	if err := s.SaveFavourite(ctx, p, online, discovery.SaveFavouriteRequest{}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{me, pgtest.UUID()} {
		if err := s.SaveFavourite(ctx, p, id, discovery.SaveFavouriteRequest{}); apperr.As(err) == nil || apperr.As(err).Kind != apperr.KindNotFound {
			t.Fatalf("save %s: %v", id, err)
		}
	}
	if d, err := s.GetHost(ctx, p, offline); err != nil || !d.IsFavourite {
		t.Fatalf("detail: %+v %v", d, err)
	}

	identitytest.Block(t, admin, me, blocked)
	page, err := s.ListFavourites(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 || page.Items[0].UserId != online || page.Items[1].UserId != offline ||
		page.Items[0].Availability != "available" || page.Items[1].Availability != "offline" || !page.Items[1].Notify {
		t.Fatalf("list (online first, blocked hidden): %+v", page.Items)
	}

	claim := func() []discovery.FavouriteAlert {
		t.Helper()
		var mine []discovery.FavouriteAlert
		_, err := s.SendFavouriteAlerts(ctx, 1000, func(_ context.Context, a discovery.FavouriteAlert) {
			if a.CustomerID == me {
				mine = append(mine, a)
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		return mine
	}
	// "Online" was online before it was saved: no alert for that session.
	if got := claim(); len(got) != 0 {
		t.Fatalf("already online: %+v", got)
	}
	setOnline := func(id string, on bool) {
		t.Helper()
		if _, err := admin.Exec(ctx, `update hosting.hosts set is_available = $2, last_heartbeat_at = now() where user_id = $1`, id, on); err != nil {
			t.Fatal(err)
		}
	}
	setOnline(offline, true)
	setOnline(blocked, true)
	if got := claim(); len(got) != 1 || got[0].HostID != offline {
		t.Fatalf("went online (blocked host never alerts): %+v", got)
	}
	// Claimed once: a second run sends nothing, and going offline and back
	// online within 6 hours sends nothing either.
	if got := claim(); len(got) != 0 {
		t.Fatalf("second run: %+v", got)
	}
	setOnline(offline, false)
	setOnline(offline, true)
	if got := claim(); len(got) != 0 {
		t.Fatalf("within the gap: %+v", got)
	}
	// With alerts off, nothing is sent even after the gap.
	if _, err := admin.Exec(ctx, `update hosting.favourites set last_notified_at = now() - interval '7 hours' where customer_id = $1`, me); err != nil {
		t.Fatal(err)
	}
	off := false
	if err := s.SaveFavourite(ctx, p, offline, discovery.SaveFavouriteRequest{Notify: &off}); err != nil {
		t.Fatal(err)
	}
	if got := claim(); len(got) != 0 {
		t.Fatalf("notify off: %+v", got)
	}
	on := true
	if err := s.SaveFavourite(ctx, p, offline, discovery.SaveFavouriteRequest{Notify: &on}); err != nil {
		t.Fatal(err)
	}
	if got := claim(); len(got) != 1 {
		t.Fatalf("after the gap: %+v", got)
	}

	if err := s.RemoveFavourite(ctx, p, offline); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveFavourite(ctx, p, offline); err != nil {
		t.Fatal(err)
	}
	if d, _ := s.GetHost(ctx, p, offline); d.IsFavourite {
		t.Fatal("still saved after removal")
	}
}
