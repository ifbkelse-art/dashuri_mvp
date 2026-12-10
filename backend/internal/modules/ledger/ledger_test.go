package ledger

import (
	"errors"
	"testing"
	"time"
)

var now = time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)

func TestTemplatesAreBalanced(t *testing.T) {
	settle, err := CallSettlement(CallCharge{CallID: "c1", CustomerID: "u1", HostID: "h1", FromPromotional: 1000, FromPurchased: 3333, HostBeans: 2599, At: now})
	if err != nil {
		t.Fatal(err)
	}
	entries := []Entry{
		PurchaseCredit("u1", "p1", "tokhash", 54000, "v1", now),
		settle,
		BeanRelease("h1", "e1", 2599, now),
		WithdrawalRequested("h1", "w1", 100000, now),
		PayoutSettled("h1", "w1", 100000, true, now),
		PayoutSettled("h1", "w2", 100000, false, now),
		PromoExpiry("u1", "g1", 500, now),
		PurchaseReversal("u1", "p1", 20000, now),
		BeanClawback("h1", "case1", 1500, now),
	}
	for _, e := range entries {
		if err := e.Validate(); err != nil {
			t.Errorf("%s: %v", e.Type, err)
		}
	}
}

func TestUnbalancedRejected(t *testing.T) {
	e := Entry{IdempotencyKey: "k", Postings: []Posting{
		{User("u1", UserDiamondPurchased), Diamond, -10},
		{System(SystemDiamondConsumed), Diamond, 9},
	}}
	if !errors.Is(e.Validate(), ErrUnbalanced) {
		t.Fatal("expected ErrUnbalanced")
	}
}

func TestCrossCurrencyCannotBalance(t *testing.T) {
	// Diamonds and Beans are separate currencies: a Diamond debit cannot be
	// balanced by a Bean credit.
	e := Entry{IdempotencyKey: "k", Postings: []Posting{
		{User("u1", UserDiamondPurchased), Diamond, -100},
		{User("h1", UserBeanHeld), Bean, 100},
	}}
	if !errors.Is(e.Validate(), ErrUnbalanced) {
		t.Fatal("expected ErrUnbalanced")
	}
}

func TestWrongCurrencyForAccount(t *testing.T) {
	e := Entry{IdempotencyKey: "k", Postings: []Posting{
		{User("u1", UserDiamondPurchased), Bean, -1},
		{System(SystemBeanIssued), Bean, 1},
	}}
	if !errors.Is(e.Validate(), ErrCurrencyAccount) {
		t.Fatal("expected ErrCurrencyAccount")
	}
}

func TestSettlementKeyIsPerCall(t *testing.T) {
	a, _ := CallSettlement(CallCharge{CallID: "c9", CustomerID: "u", HostID: "h", FromPurchased: 10, At: now})
	b, _ := CallSettlement(CallCharge{CallID: "c9", CustomerID: "u", HostID: "h", FromPurchased: 99, At: now})
	if a.IdempotencyKey != b.IdempotencyKey {
		t.Fatal("two settlements of one call must share the idempotency key")
	}
	if _, err := CallSettlement(CallCharge{CallID: "c0"}); !errors.Is(err, ErrNothingToSettle) {
		t.Fatal("zero charge must not produce an entry")
	}
}

func TestMissingKeyRejected(t *testing.T) {
	e := PurchaseCredit("u1", "p1", "", 1, "v1", now)
	e.IdempotencyKey = ""
	if !errors.Is(e.Validate(), ErrMissingKey) {
		t.Fatal("expected ErrMissingKey")
	}
}

func TestGiftSendIsBalancedAndKeyedPerGift(t *testing.T) {
	e, err := GiftSend(GiftCharge{GiftTransactionID: "g1", CallID: "c1", CustomerID: "u1", HostID: "h1", GiftID: "rose",
		FromPromotional: 500, FromPurchased: 1000, HostBeans: 899, RuleSetVersion: "v1", At: now})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Validate(); err != nil {
		t.Fatal(err)
	}
	if e.IdempotencyKey != "gift_send:g1" || e.Type != EntryGiftSend || e.Reference != "g1" {
		t.Fatalf("bad entry %+v", e)
	}
	var diamonds, beans int64
	for _, p := range e.Postings {
		if p.Account.UserID == "u1" {
			diamonds += p.Amount
		}
		if p.Account.UserID == "h1" {
			beans += p.Amount
		}
	}
	if diamonds != -1500 || beans != 899 {
		t.Fatalf("customer %d, host %d", diamonds, beans)
	}
}

func TestGiftSendRejectsInvalid(t *testing.T) {
	for _, c := range []GiftCharge{
		{GiftTransactionID: "g", CustomerID: "u", HostID: "h"},                                         // nothing charged
		{GiftTransactionID: "g", CustomerID: "u", HostID: "u", FromPurchased: 10},                      // self gift
		{GiftTransactionID: "", CustomerID: "u", HostID: "h", FromPurchased: 10},                       // no id
		{GiftTransactionID: "g", CustomerID: "u", HostID: "h", FromPurchased: 10, HostBeans: -1},       // negative beans
		{GiftTransactionID: "g", CustomerID: "u", HostID: "h", FromPromotional: -5, FromPurchased: 10}, // negative split
	} {
		if _, err := GiftSend(c); !errors.Is(err, ErrInvalidGiftCharge) {
			t.Fatalf("%+v: want ErrInvalidGiftCharge, got %v", c, err)
		}
	}
}

func TestPayoutTemplatesBalanceAndKeys(t *testing.T) {
	at := time.Unix(0, 0)
	for _, e := range []Entry{
		WithdrawalRequested("h", "w1", 100000, at),
		WithdrawalReleased("h", "w1", 100000, at),
		PayoutAttemptPaid("h", "w1", "a1", 100000, 0, at),
		PayoutAttemptReversed("h", "w1", "a1", 100000, 0, at),
		PayoutAttemptPaid("h", "w1", "a1", 100000, 5000, at),
		PayoutAttemptReversed("h", "w1", "a1", 100000, 5000, at),
		PayoutAttemptPaid("h", "w1", "a1", 100000, 100000, at),
		PayoutAttemptPaid("h", "w1", "a1", 100000, 999999, at),
	} {
		if err := e.Validate(); err != nil {
			t.Fatalf("%s: %v", e.Type, err)
		}
	}
	// A retried attempt must not collide with the first attempt's keys.
	if PayoutAttemptPaid("h", "w1", "a1", 1, 0, at).IdempotencyKey == PayoutAttemptPaid("h", "w1", "a2", 1, 0, at).IdempotencyKey {
		t.Fatal("paid keys must be per attempt")
	}
	if WithdrawalReleased("h", "w1", 1, at).IdempotencyKey != "withdrawal_released:w1" {
		t.Fatal("release key must be per withdrawal")
	}
}

// The 5% fee is booked apart from what the bank sent: ₹500 withdrawn
// (1,00,000 Beans) = 95,000 Beans paid out (₹475) + 5,000 Beans fee (₹25).
func TestPayoutFeeIsBookedApart(t *testing.T) {
	at := time.Unix(0, 0)
	fee := PayoutFeeBeans(100000, 50000, 2500)
	if fee != 5000 {
		t.Fatalf("fee beans %d", fee)
	}
	legs := map[AccountKind]int64{}
	for _, p := range PayoutAttemptPaid("h", "w1", "a1", 100000, fee, at).Postings {
		legs[p.Account.Kind] += p.Amount
	}
	if legs[UserBeanPayoutPending] != -100000 || legs[SystemBeanPaidOut] != 95000 || legs[SystemBeanPayoutFee] != 5000 {
		t.Fatalf("paid legs %v", legs)
	}
	back := map[AccountKind]int64{}
	for _, p := range PayoutAttemptReversed("h", "w1", "a1", 100000, fee, at).Postings {
		back[p.Account.Kind] += p.Amount
	}
	for k, v := range legs {
		if back[k] != -v {
			t.Fatalf("reversal does not mirror %s: %d vs %d", k, back[k], v)
		}
	}
	// Odd Beans: the half paisa rounds down, never above the withdrawal.
	for _, c := range [][4]int64{{100001, 50000, 2500, 5000}, {0, 0, 0, 0}, {100000, 50000, 0, 0}, {3, 1, 5, 3}} {
		if got := PayoutFeeBeans(c[0], c[1], c[2]); got != c[3] {
			t.Fatalf("PayoutFeeBeans(%d,%d,%d) = %d, want %d", c[0], c[1], c[2], got, c[3])
		}
	}
}

// Money flows one way (Economy V2 rule): Beans can never become Diamonds.
// No template credits a user's Diamonds in an entry that touches Beans, and
// Beans only ever arrive from Diamonds spent (call settlement, gift).
func TestBeansNeverBecomeDiamonds(t *testing.T) {
	settle, _ := CallSettlement(CallCharge{CallID: "c1", CustomerID: "u1", HostID: "h1", FromPurchased: 600, HostBeans: 360, At: now})
	gift, _ := GiftSend(GiftCharge{GiftTransactionID: "g1", CallID: "c1", CustomerID: "u1", HostID: "h1", GiftID: "rose", FromPurchased: 10, HostBeans: 6, At: now})
	adjD, _ := Adjustment("a1", User("u1", UserDiamondPurchased), 100, "r", "p", "q", now)
	adjB, _ := Adjustment("a2", User("h1", UserBeanAvailable), 100, "r", "p", "q", now)
	entries := []Entry{
		PurchaseCredit("u1", "p1", "tokhash", 1200, "v1", now), settle, gift, adjD, adjB,
		BeanRelease("h1", "e1", 360, now), WithdrawalRequested("h1", "w1", 100000, now),
		WithdrawalReleased("h1", "w1", 100000, now), PayoutSettled("h1", "w1", 100000, true, now),
		PayoutAttemptPaid("h1", "w1", "a1", 100000, 5000, now), PayoutAttemptReversed("h1", "w1", "a1", 100000, 5000, now),
		PromoExpiry("u1", "g1", 500, now), PurchaseReversal("u1", "p1", 200, now), BeanClawback("h1", "case1", 60, now),
	}
	for _, e := range entries {
		var userDiamondsIn, beans bool
		var diamondsSpent int64
		var beansToHost int64
		for _, p := range e.Postings {
			if p.Currency == Diamond && p.Account.UserID != "" {
				if p.Amount > 0 {
					userDiamondsIn = true
				} else {
					diamondsSpent -= p.Amount
				}
			}
			if p.Currency == Bean {
				beans = true
				if p.Account.Kind == UserBeanHeld && p.Amount > 0 && e.Type != EntryBeanRelease {
					beansToHost += p.Amount
				}
			}
		}
		if userDiamondsIn && beans {
			t.Errorf("%s credits Diamonds in an entry that moves Beans", e.Type)
		}
		if beansToHost > 0 && diamondsSpent == 0 {
			t.Errorf("%s earns Beans without spending Diamonds", e.Type)
		}
	}
}
