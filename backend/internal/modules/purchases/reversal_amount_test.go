package purchases

import "testing"

// Checklist #25: a refund takes back only Diamonds that are still unspent
// and not committed to a live call. Reservations draw on promotional
// Diamonds first, so only the rest of a reservation protects purchased ones.
func TestReversalAmount(t *testing.T) {
	cases := []struct {
		name                                     string
		bought, purchased, promotional, reserved int64
		want                                     int64
	}{
		{"all unspent", 4000, 4000, 0, 0, 4000},
		{"part spent", 4000, 1000, 0, 0, 1000},
		{"all spent", 4000, 0, 0, 0, 0},
		{"other purchases unspent: cap at this purchase", 4000, 9000, 0, 0, 4000},
		{"live call holds part", 4000, 4000, 0, 1500, 2500},
		{"live call holds all", 4000, 1000, 0, 1500, 0},
		{"promotional covers the reservation", 4000, 4000, 2000, 1500, 4000},
		{"promotional covers part of it", 4000, 4000, 500, 1500, 3000},
	}
	for _, c := range cases {
		got := ReversalAmount(PurchaseRecord{Diamonds: c.bought}, c.purchased, c.promotional, c.reserved)
		if got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
}

func TestDirectDiamondsAddsTheBonusRoundedDown(t *testing.T) {
	cases := []struct{ base, bps, want int64 }{
		{54000, 1000, 59400}, {4000, 1000, 4400}, {12500, 1000, 13750},
		{26000, 1000, 28600}, {100, 1000, 110}, {15, 1000, 16}, {54000, 0, 54000},
	}
	for _, c := range cases {
		if got := DirectDiamonds(c.base, c.bps); got != c.want {
			t.Errorf("DirectDiamonds(%d, %d) = %d, want %d", c.base, c.bps, got, c.want)
		}
	}
}

func TestCheckoutContactIsAnIndianMobileOrEmpty(t *testing.T) {
	cases := map[string]string{"919999999999": "+919999999999", "+91 99999 99999": "+919999999999", "9999999999": "+919999999999", "": "", "12345": ""}
	for in, want := range cases {
		if got := CheckoutContact(in); got != want {
			t.Errorf("CheckoutContact(%q) = %q, want %q", in, got, want)
		}
	}
}
