package economy

import "testing"

// Economy V2 (founder, 10 Dec 2026): 1 Diamond spent = 0.6 Beans,
// 200 Beans = ₹1, minimum withdrawal 1,00,000 Beans (₹500).
func TestConversionMatchesFounderDecision(t *testing.T) {
	r := Founder()
	if b, _ := r.BeansForDiamonds(10); b != 6 {
		t.Fatalf("10 D → %d Beans, want 6", b)
	}
	if b, _ := r.BeansForDiamonds(30000); b != 18000 {
		t.Fatalf("30,000 D → %d Beans, want 18,000", b)
	}
	if p := r.PaiseForBeans(200); p != 100 {
		t.Fatalf("200 Beans → %d paise, want 100 (₹1)", p)
	}
	if b := r.MinWithdrawalBeans(); b != 100000 {
		t.Fatalf("₹500 minimum = %d Beans, want 100,000", b)
	}
	if b := r.BeansForPaise(1000); b != 2000 {
		t.Fatalf("₹10 = %d Beans, want 2,000", b)
	}
}

func TestConversionRoundsDownOnTotalsNotPerSecond(t *testing.T) {
	r := Founder()
	// 1 Diamond → 0.6 Beans: floor gives 0. Summing per-second floors
	// would under-pay; calls convert the total once.
	if b, _ := r.BeansForDiamonds(1); b != 0 {
		t.Fatalf("got %d", b)
	}
	if b, _ := r.BeansForDiamonds(653); b != 391 { // 653 × 0.6 = 391.8
		t.Fatalf("got %d", b)
	}
}

// Every Diamond amount the rules set is a multiple of PriceStep, so Beans
// are always whole: 5 Diamonds = 3 Beans.
func TestEveryPriceIsAMultipleOfFiveAndGivesWholeBeans(t *testing.T) {
	r := Founder()
	if r.PriceStep != 5 {
		t.Fatalf("price step %d, want 5", r.PriceStep)
	}
	for i, p := range r.LevelPrices {
		if p <= 0 || p%r.PriceStep != 0 {
			t.Fatalf("L%d price %d is not a positive multiple of 5", i+1, p)
		}
		if b, _ := r.BeansForDiamonds(p); b*r.DiamondsDenominator != p*r.BeansNumerator {
			t.Fatalf("L%d price %d gives a fractional Bean", i+1, p)
		}
	}
	// One second at any level price is a whole number of Diamonds too.
	for _, p := range r.LevelPrices {
		if p%60 != 0 {
			t.Fatalf("price %d per minute is not a whole number per second", p)
		}
	}
}

// Level prices (Diamonds per minute → Beans per minute for the host).
func TestLevelPrices(t *testing.T) {
	r := Founder()
	want := map[int][2]int64{1: {600, 360}, 2: {900, 540}, 3: {1200, 720}, 4: {1800, 1080}, 5: {2400, 1440}}
	for level, w := range want {
		p := r.PriceForLevel(level)
		b, _ := r.BeansForDiamonds(p)
		if p != w[0] || b != w[1] {
			t.Fatalf("L%d = %d D → %d Beans, want %d → %d", level, p, b, w[0], w[1])
		}
	}
	// Above the table: the top price. Below 1: the first.
	if r.PriceForLevel(10) != 2400 || r.PriceForLevel(0) != 600 {
		t.Fatalf("clamp %d %d", r.PriceForLevel(10), r.PriceForLevel(0))
	}
	if n, ok := r.NextLevelPrice(1); !ok || n != 900 {
		t.Fatalf("next after L1 = %d %v", n, ok)
	}
	if _, ok := r.NextLevelPrice(5); ok {
		t.Fatal("L5 has no higher price")
	}
	if _, ok := r.NextLevelPrice(8); ok {
		t.Fatal("L8 has no higher price")
	}
}

func TestHostShare(t *testing.T) {
	r := Founder()
	// ₹19 for 1,200 Diamonds: 720 Beans = ₹3.60 = 18.94%.
	if got := r.HostShareBps(1200, 1900); got != 1894 {
		t.Fatalf("share %d bps, want 1894", got)
	}
	if r.MaxHostShareBps != 3600 {
		t.Fatalf("max share %d", r.MaxHostShareBps)
	}
	if r.HostShareBps(0, 100) != 0 || r.HostShareBps(100, 0) != 0 {
		t.Fatal("zero inputs must give 0")
	}
}

func TestPerSecondBilling(t *testing.T) {
	r := Founder()
	cases := map[int64]int64{1: 10, 15: 150, 30: 300, 60: 600, 65: 650, 0: 0}
	for secs, want := range cases {
		if got := r.DiamondsForSeconds(600, secs); got != want {
			t.Errorf("%ds at 600/min = %d, want %d", secs, got, want)
		}
	}
}

func TestStartRequiresSixtySeconds(t *testing.T) {
	r := Founder()
	if r.CanStartCall(599, 600) {
		t.Fatal("59.9 s of balance must not start a call")
	}
	if !r.CanStartCall(600, 600) {
		t.Fatal("60 s of balance must start a call")
	}
}

func TestXPAndLevels(t *testing.T) {
	r := Founder()
	if xp := r.XP(1000, 1000); xp != 9000 {
		t.Fatalf("XP = %d, want 9,000", xp)
	}
	if l := r.LevelForXP(31999); l != 1 {
		t.Fatalf("level %d", l)
	}
	if l := r.LevelForXP(32000); l != 2 {
		t.Fatalf("level %d", l)
	}
}

func TestOverflowGuard(t *testing.T) {
	if _, err := Founder().BeansForDiamonds(1 << 62); err == nil {
		t.Fatal("expected overflow error")
	}
}
