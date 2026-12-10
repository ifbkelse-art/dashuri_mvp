//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"dashuri/backend/internal/modules/economy"
	"dashuri/backend/internal/testsupport/pgtest"
)

// The migrated catalogue matches Economy V2 (founder, 10 Dec 2026): every
// Diamond amount is a multiple of 5, no regular pack gives hosts more than
// 36% of what the customer pays, and Google Play packs give 85% of the
// direct Razorpay amount (rounded to 5).
func TestEconomyV2Catalogue(t *testing.T) {
	_, adm := pgtest.Pools(t)
	ctx := context.Background()
	r := economy.Founder()

	want := map[string][3]int64{ // product → price paise, Play Diamonds, direct Diamonds
		"diamonds_1020": {1900, 1020, 1200}, "diamonds_2680": {4900, 2680, 3150},
		"diamonds_5570": {9900, 5570, 6550}, "diamonds_14400": {24900, 14400, 16940},
		"diamonds_29395": {49900, 29395, 34580}, "diamonds_59915": {99900, 59915, 70490},
		"diamonds_152560": {249900, 152560, 179480}, "diamonds_307855": {499900, 307855, 362180},
	}
	rows, err := adm.Query(ctx, `select product_id, price_paise, diamonds, direct_diamonds
		from economy.diamond_packages where active order by sort_order`)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for rows.Next() {
		var id string
		var price, play, direct int64
		if err := rows.Scan(&id, &price, &play, &direct); err != nil {
			t.Fatal(err)
		}
		seen++
		w, ok := want[id]
		if !ok {
			t.Fatalf("unexpected active pack %s", id)
		}
		if price != w[0] || play != w[1] || direct != w[2] {
			t.Fatalf("%s = ₹%d, %d Play, %d direct; want %v", id, price/100, play, direct, w)
		}
		if play%r.PriceStep != 0 || direct%r.PriceStep != 0 {
			t.Fatalf("%s amounts are not multiples of 5", id)
		}
		if s := r.HostShareBps(direct, price); s > r.MaxHostShareBps {
			t.Fatalf("%s direct host share %d bps > %d", id, s, r.MaxHostShareBps)
		}
		if s := r.HostShareBps(play, price); s > r.MaxHostShareBps {
			t.Fatalf("%s Play host share %d bps > %d", id, s, r.MaxHostShareBps)
		}
		// 63 Diamonds per ₹1 at least, and Play = 85% of direct rounded to 5.
		if direct*100 < 63*price {
			t.Fatalf("%s gives %d Diamonds for ₹%d, below 63 per ₹1", id, direct, price/100)
		}
		if exp := (direct*85 + 250) / 500 * 5; play != exp {
			t.Fatalf("%s Play %d, want 85%% of %d = %d", id, play, direct, exp)
		}
	}
	if rows.Err() != nil || seen != len(want) {
		t.Fatalf("active packs %d, want %d (%v)", seen, len(want), rows.Err())
	}

	wantGifts := map[string]int64{"rose": 10, "teddy": 50, "watch": 100, "gold_ring": 200, "diamond_ring": 500,
		"luxury_gift": 1000, "royal_gift": 2000, "premium_gift": 5000, "super_gift": 10000, "elite_gift": 30000}
	grows, err := adm.Query(ctx, `select id, diamond_price from gifts.catalogue where active`)
	if err != nil {
		t.Fatal(err)
	}
	gifts := 0
	for grows.Next() {
		var id string
		var price int64
		if err := grows.Scan(&id, &price); err != nil {
			t.Fatal(err)
		}
		gifts++
		if price != wantGifts[id] || price%r.PriceStep != 0 {
			t.Fatalf("gift %s costs %d, want %d", id, price, wantGifts[id])
		}
	}
	if gifts != len(wantGifts) {
		t.Fatalf("active gifts %d", gifts)
	}

	// The database refuses amounts that are not multiples of 5.
	if _, err := adm.Exec(ctx, `update gifts.catalogue set diamond_price = 12 where id = 'rose'`); err == nil {
		t.Fatal("gift price 12 accepted")
	}
	if _, err := adm.Exec(ctx, `update economy.diamond_packages set direct_diamonds = 1201 where product_id = 'diamonds_1020'`); err == nil {
		t.Fatal("pack amount 1201 accepted")
	}
	// The rule set the API posts with exists (ledger FK).
	var n int
	if err := adm.QueryRow(ctx, `select count(*) from economy.rule_sets where version = $1`, r.Version).Scan(&n); err != nil || n != 1 {
		t.Fatalf("rule set %s rows %d err %v", r.Version, n, err)
	}
}
