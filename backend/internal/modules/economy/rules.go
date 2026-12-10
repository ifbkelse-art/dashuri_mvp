// Package economy holds Dashuri's business rules as data. Every number here
// is configurable and versioned (table economy.rule_sets); code reads the
// active Rules instead of hard-coding constants. Every ledger entry records
// the rule-set version it was computed with.
package economy

import (
	"errors"
	"math"
	"time"
)

// Rules is one immutable, versioned rule set.
type Rules struct {
	Version string

	// Conversion: BeansNumerator Beans per DiamondsDenominator Diamonds spent.
	// Economy V2 (founder, 10 Dec 2026): 1 Diamond spent = 0.6 Beans (3 per 5).
	BeansNumerator      int64
	DiamondsDenominator int64

	// Bean value as a fraction of a paisa: 1 Bean = ₹0.005 = 1/2 paisa (S3).
	PaisePerBeanNumerator   int64
	PaisePerBeanDenominator int64

	// Call prices in Diamonds per minute, set by the host's level (Economy
	// V2, founder 10 Dec 2026): LevelPrices[i] is the price at level i+1;
	// every level above the table pays the last price. Hosts cannot choose
	// their own price. See PriceForLevel.
	LevelPrices []int64

	// PriceStep: every Diamond amount (call price, gift, pack) is a multiple
	// of it, so 0.6 Beans per Diamond always gives whole Beans.
	PriceStep int64
	// MaxHostShareBps caps the host's share of what a customer pays for any
	// regular pack, in basis points (3600 = 36%). Checked by tests.
	MaxHostShareBps int64

	// XP = XPDiamondWeight × Diamonds purchased + XPBeanWeight × Beans earned (R3-3, S8).
	XPDiamondWeight int64
	XPBeanWeight    int64
	// XPThresholds[i] is the XP needed for level i+1. UNRESOLVED (P12 proposal used).
	XPThresholds []int64

	// Wallet and payouts (C19, S5).
	BeanHoldPeriod     time.Duration
	MinWithdrawalPaise int64
	// WithdrawalFeeBps is the processing fee taken from each host withdrawal,
	// in basis points (500 = 5%). Founder decision 10 Dec 2026: 5%, no TDS and
	// no PAN; the host receives the amount less this fee. Overridden by
	// PAYOUT_FEE_BPS.
	WithdrawalFeeBps       int64
	PromoDiamondTTL        time.Duration
	MinStartBalanceSeconds int64
	LowBalanceWarnSeconds  int64

	// Call metering (S6). Interruptions at least this long are not billed.
	// TECHNICAL ASSUMPTION, not a founder decision; tune with real data.
	InterruptionThreshold time.Duration
	// Order in which Diamonds are spent. UNRESOLVED; "promotional_first" assumed.
	SpendOrder string
}

// Founder returns the rule set confirmed on 2026-11-17. Values marked
// UNRESOLVED are proposals and must be confirmed before launch.
func Founder() Rules {
	return Rules{
		Version:                 "2026-12-10-economy-v2",
		BeansNumerator:          3,
		DiamondsDenominator:     5,
		PaisePerBeanNumerator:   1,
		PaisePerBeanDenominator: 2,
		LevelPrices:             []int64{600, 900, 1200, 1800, 2400},
		PriceStep:               5,
		MaxHostShareBps:         3600,
		XPDiamondWeight:         8,
		XPBeanWeight:            1,
		XPThresholds:            []int64{0, 32000, 100000, 250000, 600000, 1500000, 3500000, 8000000, 18000000, 40000000}, // UNRESOLVED (P12)
		BeanHoldPeriod:          7 * 24 * time.Hour,
		MinWithdrawalPaise:      50000, // ₹500
		WithdrawalFeeBps:        500,   // 5% processing fee
		PromoDiamondTTL:         30 * 24 * time.Hour,
		MinStartBalanceSeconds:  60,
		LowBalanceWarnSeconds:   30,
		InterruptionThreshold:   10 * time.Second,
		SpendOrder:              "promotional_first",
	}
}

var (
	ErrOverflow = errors.New("amount_overflow")
)

// BeansForDiamonds converts Diamonds spent to Beans earned, rounding DOWN.
// Apply it once to a call's total, never per second, so rounding cannot
// accumulate. The sub-Bean remainder is not credited to anyone (residue
// policy UNRESOLVED; see financial-ledger-design.md).
func (r Rules) BeansForDiamonds(diamonds int64) (int64, error) {
	if diamonds < 0 {
		return 0, errors.New("negative diamonds")
	}
	if diamonds > math.MaxInt64/r.BeansNumerator {
		return 0, ErrOverflow
	}
	return diamonds * r.BeansNumerator / r.DiamondsDenominator, nil
}

// DiamondsForSeconds is per-second proportional billing, rounded DOWN in the
// customer's favour, computed once on the final billable seconds (S6).
func (r Rules) DiamondsForSeconds(ratePerMinute, seconds int64) int64 {
	if seconds <= 0 || ratePerMinute <= 0 {
		return 0
	}
	return ratePerMinute * seconds / 60
}

// SecondsAffordable is how long a balance lasts at a rate.
func (r Rules) SecondsAffordable(balance, ratePerMinute int64) int64 {
	if ratePerMinute <= 0 || balance <= 0 {
		return 0
	}
	return balance * 60 / ratePerMinute
}

// CanStartCall: the balance must cover MinStartBalanceSeconds (S6).
func (r Rules) CanStartCall(availableDiamonds, ratePerMinute int64) bool {
	return r.SecondsAffordable(availableDiamonds, ratePerMinute) >= r.MinStartBalanceSeconds
}

// PaiseForBeans converts Beans to INR paise, rounding DOWN.
func (r Rules) PaiseForBeans(beans int64) int64 {
	return beans * r.PaisePerBeanNumerator / r.PaisePerBeanDenominator
}

// BeansForPaise converts a paise amount (e.g. the ₹500 minimum withdrawal) to Beans.
func (r Rules) BeansForPaise(paise int64) int64 {
	return paise * r.PaisePerBeanDenominator / r.PaisePerBeanNumerator
}

// MinWithdrawalBeans is the ₹500 minimum expressed in Beans.
func (r Rules) MinWithdrawalBeans() int64 { return r.BeansForPaise(r.MinWithdrawalPaise) }

// WithdrawalFeePaise is the processing fee on a withdrawal of grossPaise,
// rounded down to a whole paisa.
func (r Rules) WithdrawalFeePaise(grossPaise int64) int64 {
	return grossPaise * r.WithdrawalFeeBps / 10000
}

// XP for lifetime eligible purchases and earnings. Never decreases with
// spending or withdrawals; reversals subtract the original grant.
func (r Rules) XP(eligibleDiamondsPurchased, eligibleBeansEarned int64) int64 {
	return r.XPDiamondWeight*eligibleDiamondsPurchased + r.XPBeanWeight*eligibleBeansEarned
}

// LevelForXP returns the 1-based shared account level.
func (r Rules) LevelForXP(xp int64) int {
	level := 1
	for i, t := range r.XPThresholds {
		if xp >= t {
			level = i + 1
		}
	}
	return level
}

// PriceForLevel is the call price in Diamonds per minute for a host at
// level. Levels below 1 pay the first price; levels above the table pay the
// last one.
func (r Rules) PriceForLevel(level int) int64 {
	if len(r.LevelPrices) == 0 {
		return 0
	}
	return r.LevelPrices[min(max(level, 1), len(r.LevelPrices))-1]
}

// NextLevelPrice is the price one level up, or false at the top price.
func (r Rules) NextLevelPrice(level int) (int64, bool) {
	level = max(level, 1)
	if level >= len(r.LevelPrices) {
		return 0, false
	}
	return r.LevelPrices[level], true
}

// HostShareBps is the share of a pack's price (paise, GST included) that
// reaches hosts when all its Diamonds are spent on them, in basis points,
// rounded down.
func (r Rules) HostShareBps(diamonds, pricePaise int64) int64 {
	if diamonds <= 0 || pricePaise <= 0 {
		return 0
	}
	beans := diamonds * r.BeansNumerator / r.DiamondsDenominator
	return beans * r.PaisePerBeanNumerator * 10000 / (r.PaisePerBeanDenominator * pricePaise)
}
