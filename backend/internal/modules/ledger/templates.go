package ledger

import (
	"errors"
	"time"
)

// Templates build the only entries the application may post. Handlers and
// services never assemble postings by hand.

// PurchaseCredit: a verified Google Play purchase adds purchased Diamonds.
func PurchaseCredit(userID, purchaseID, tokenHash string, diamonds int64, rules string, at time.Time) Entry {
	return Entry{
		Type: EntryPurchaseCredit, IdempotencyKey: "purchase_credit:" + tokenHash, RuleSetVersion: rules,
		Reference: purchaseID, OccurredAt: at,
		Postings: []Posting{
			{System(SystemDiamondIssuedPurchased), Diamond, -diamonds},
			{User(userID, UserDiamondPurchased), Diamond, diamonds},
		},
	}
}

// CallCharge is the server-computed outcome of one paid call.
type CallCharge struct {
	CallID, CustomerID, HostID string
	FromPromotional            int64 // Diamonds taken from the promotional bucket
	FromPurchased              int64 // Diamonds taken from the purchased bucket
	HostBeans                  int64 // BeansForDiamonds(total), computed once
	RuleSetVersion             string
	At                         time.Time
}

var ErrNothingToSettle = errors.New("ledger: call has no charge")

// CallSettlement moves spent Diamonds to consumption and credits the host's
// Beans into the 7-day hold. One entry per call (key = call id).
func CallSettlement(c CallCharge) (Entry, error) {
	total := c.FromPromotional + c.FromPurchased
	if total <= 0 {
		return Entry{}, ErrNothingToSettle
	}
	var ps []Posting
	if c.FromPromotional > 0 {
		ps = append(ps, Posting{User(c.CustomerID, UserDiamondPromotional), Diamond, -c.FromPromotional})
	}
	if c.FromPurchased > 0 {
		ps = append(ps, Posting{User(c.CustomerID, UserDiamondPurchased), Diamond, -c.FromPurchased})
	}
	ps = append(ps, Posting{System(SystemDiamondConsumed), Diamond, total})
	if c.HostBeans > 0 {
		ps = append(ps,
			Posting{System(SystemBeanIssued), Bean, -c.HostBeans},
			Posting{User(c.HostID, UserBeanHeld), Bean, c.HostBeans},
		)
	}
	return Entry{
		Type: EntryCallSettlement, IdempotencyKey: "call_settlement:" + c.CallID, RuleSetVersion: c.RuleSetVersion,
		Reference: c.CallID, OccurredAt: c.At, Postings: ps,
		Metadata: map[string]string{"customer_id": c.CustomerID, "host_id": c.HostID},
	}, nil
}

// BeanRelease moves Beans whose 7-day hold has ended to available.
// Key includes the source entry so each held amount is released once.
func BeanRelease(hostID, sourceEntryID string, beans int64, at time.Time) Entry {
	return Entry{
		Type: EntryBeanRelease, IdempotencyKey: "bean_release:" + sourceEntryID, Reference: sourceEntryID, OccurredAt: at,
		Postings: []Posting{
			{User(hostID, UserBeanHeld), Bean, -beans},
			{User(hostID, UserBeanAvailable), Bean, beans},
		},
	}
}

// WithdrawalRequested reserves available Beans for the next payout cycle.
func WithdrawalRequested(hostID, withdrawalID string, beans int64, at time.Time) Entry {
	return Entry{
		Type: EntryWithdrawalRequested, IdempotencyKey: "withdrawal:" + withdrawalID, Reference: withdrawalID, OccurredAt: at,
		Postings: []Posting{
			{User(hostID, UserBeanAvailable), Bean, -beans},
			{User(hostID, UserBeanPayoutPending), Bean, beans},
		},
	}
}

// PayoutSettled closes a withdrawal: paid (Beans leave the platform) or
// failed (Beans return to available).
func PayoutSettled(hostID, withdrawalID string, beans int64, paid bool, at time.Time) Entry {
	if paid {
		return Entry{
			Type: EntryPayoutPaid, IdempotencyKey: "payout_paid:" + withdrawalID, Reference: withdrawalID, OccurredAt: at,
			Postings: []Posting{
				{User(hostID, UserBeanPayoutPending), Bean, -beans},
				{System(SystemBeanPaidOut), Bean, beans},
			},
		}
	}
	return Entry{
		Type: EntryPayoutFailed, IdempotencyKey: "payout_failed:" + withdrawalID, Reference: withdrawalID, OccurredAt: at,
		Postings: []Posting{
			{User(hostID, UserBeanPayoutPending), Bean, -beans},
			{User(hostID, UserBeanAvailable), Bean, beans},
		},
	}
}

// PromoExpiry removes promotional Diamonds 30 days after grant (S5).
func PromoExpiry(userID, grantEntryID string, diamonds int64, at time.Time) Entry {
	return Entry{
		Type: EntryPromoExpiry, IdempotencyKey: "promo_expiry:" + grantEntryID, Reference: grantEntryID, OccurredAt: at,
		Postings: []Posting{
			{User(userID, UserDiamondPromotional), Diamond, -diamonds},
			{System(SystemDiamondExpired), Diamond, diamonds},
		},
	}
}

// PurchaseReversal removes the still-unspent part of a refunded or
// charged-back purchase. Diamonds already spent cannot be taken back from the
// customer; the shortfall is recorded as a loss in the reversal record and
// handled by fraud review (account restriction, Bean clawback from held Beans).
func PurchaseReversal(userID, purchaseID string, unspentToRemove int64, at time.Time) Entry {
	return Entry{
		Type: EntryPurchaseReversal, IdempotencyKey: "purchase_reversal:" + purchaseID, Reference: purchaseID, OccurredAt: at,
		Postings: []Posting{
			{User(userID, UserDiamondPurchased), Diamond, -unspentToRemove},
			{System(SystemDiamondReversed), Diamond, unspentToRemove},
		},
	}
}

// BeanClawback reverses Beans still in hold after fraud or a chargeback.
func BeanClawback(hostID, caseID string, beans int64, at time.Time) Entry {
	return Entry{
		Type: EntryBeanClawback, IdempotencyKey: "bean_clawback:" + caseID, Reference: caseID, OccurredAt: at,
		Postings: []Posting{
			{User(hostID, UserBeanHeld), Bean, -beans},
			{System(SystemBeanClawedBack), Bean, beans},
		},
	}
}

// ErrAdjustment reports an adjustment that cannot be posted.
var ErrAdjustment = errors.New("ledger: adjustment must target a user wallet account with a non-zero amount in its currency")

// Adjustment posts a dual-control manual correction (proposal + a second,
// different approver) to one user wallet account against the currency's
// adjustment system account. History is never edited: a correction is a new
// entry. Key: adjustment:<proposal id>.
func Adjustment(proposalID string, account AccountRef, amount int64, reason, proposedBy, approvedBy string, at time.Time) (Entry, error) {
	cur := currencyOf(account.Kind)
	if account.UserID == "" || amount == 0 || cur == "" || proposalID == "" {
		return Entry{}, ErrAdjustment
	}
	sys := System(SystemDiamondAdjustment)
	if cur == Bean {
		sys = System(SystemBeanAdjustment)
	}
	return Entry{
		Type: EntryAdjustment, IdempotencyKey: "adjustment:" + proposalID, Reference: proposalID, OccurredAt: at,
		Postings: []Posting{
			{account, cur, amount},
			{sys, cur, -amount},
		},
		Metadata: map[string]string{"reason": reason, "proposed_by": proposedBy, "approved_by": approvedBy},
	}, nil
}

// GiftCharge is the server-computed outcome of one virtual gift: the
// catalogue price split across the customer's buckets (promotional first,
// like calls) and the host's Beans from the versioned economy rule set.
type GiftCharge struct {
	GiftTransactionID, CallID, CustomerID, HostID, GiftID string
	FromPromotional                                       int64
	FromPurchased                                         int64
	HostBeans                                             int64
	RuleSetVersion                                        string
	At                                                    time.Time
}

var ErrInvalidGiftCharge = errors.New("ledger: invalid gift charge")

// GiftSend moves the gift's Diamonds to consumption and credits the host's
// Beans into the 7-day hold, exactly like a call settlement but keyed per
// gift transaction (key gift_send:<gift transaction id>), so a retried send
// can never charge or credit twice.
func GiftSend(c GiftCharge) (Entry, error) {
	total := c.FromPromotional + c.FromPurchased
	if total <= 0 || c.FromPromotional < 0 || c.FromPurchased < 0 || c.HostBeans < 0 ||
		c.GiftTransactionID == "" || c.CustomerID == "" || c.HostID == "" || c.CustomerID == c.HostID {
		return Entry{}, ErrInvalidGiftCharge
	}
	var ps []Posting
	if c.FromPromotional > 0 {
		ps = append(ps, Posting{User(c.CustomerID, UserDiamondPromotional), Diamond, -c.FromPromotional})
	}
	if c.FromPurchased > 0 {
		ps = append(ps, Posting{User(c.CustomerID, UserDiamondPurchased), Diamond, -c.FromPurchased})
	}
	ps = append(ps, Posting{System(SystemDiamondConsumed), Diamond, total})
	if c.HostBeans > 0 {
		ps = append(ps,
			Posting{System(SystemBeanIssued), Bean, -c.HostBeans},
			Posting{User(c.HostID, UserBeanHeld), Bean, c.HostBeans},
		)
	}
	return Entry{
		Type: EntryGiftSend, IdempotencyKey: "gift_send:" + c.GiftTransactionID, RuleSetVersion: c.RuleSetVersion,
		Reference: c.GiftTransactionID, OccurredAt: c.At, Postings: ps,
		Metadata: map[string]string{"customer_id": c.CustomerID, "host_id": c.HostID, "call_id": c.CallID, "gift_id": c.GiftID},
	}, nil
}

// ---------------------------------------------------------------- payouts
//
// A withdrawal reserves Beans at request time (WithdrawalRequested). Each
// provider attempt to pay it is keyed by the attempt id, so a payout that the
// bank reverses can be retried as a new attempt without colliding with the
// first attempt's entries. The reservation is released at most once per
// withdrawal (key withdrawal_released:<withdrawal id>).

// WithdrawalReleased returns a withdrawal's reserved Beans to available
// (rejected, cancelled by the host, or abandoned after failed attempts).
func WithdrawalReleased(hostID, withdrawalID string, beans int64, at time.Time) Entry {
	return Entry{
		Type: EntryWithdrawalReleased, IdempotencyKey: "withdrawal_released:" + withdrawalID, Reference: withdrawalID, OccurredAt: at,
		Postings: []Posting{
			{User(hostID, UserBeanPayoutPending), Bean, -beans},
			{User(hostID, UserBeanAvailable), Bean, beans},
		},
	}
}

// PayoutAttemptPaid closes a reservation when the provider reports the
// payout processed: the Beans leave the platform. feeBeans of them are the
// processing fee kept by Dashuri (sys_bean_payout_fee); the rest were paid to
// the host (sys_bean_paid_out), so paid out matches what the bank sent.
func PayoutAttemptPaid(hostID, withdrawalID, attemptID string, beans, feeBeans int64, at time.Time) Entry {
	return Entry{
		Type: EntryPayoutPaid, IdempotencyKey: "payout_paid:" + attemptID, Reference: withdrawalID, OccurredAt: at,
		Postings: payoutLegs(User(hostID, UserBeanPayoutPending), -1, beans, feeBeans),
		Metadata: map[string]string{"attempt_id": attemptID},
	}
}

// PayoutAttemptReversed undoes PayoutAttemptPaid when the bank returns the
// money: the Beans (fee included) go back into the host's reservation until
// finance retries or releases the withdrawal.
func PayoutAttemptReversed(hostID, withdrawalID, attemptID string, beans, feeBeans int64, at time.Time) Entry {
	return Entry{
		Type: EntryPayoutReversed, IdempotencyKey: "payout_reversed:" + attemptID, Reference: withdrawalID, OccurredAt: at,
		Postings: payoutLegs(User(hostID, UserBeanPayoutPending), 1, beans, feeBeans),
		Metadata: map[string]string{"attempt_id": attemptID},
	}
}

// payoutLegs moves beans out of (sign -1) or back into (sign +1) the host's
// reservation against paid out and, when there is a fee, the fee account.
// The fee is clamped to [0, beans].
func payoutLegs(pending AccountRef, sign, beans, feeBeans int64) []Posting {
	feeBeans = min(max(feeBeans, 0), beans)
	ps := []Posting{{pending, Bean, sign * beans}}
	if net := beans - feeBeans; net > 0 {
		ps = append(ps, Posting{System(SystemBeanPaidOut), Bean, -sign * net})
	}
	if feeBeans > 0 {
		ps = append(ps, Posting{System(SystemBeanPayoutFee), Bean, -sign * feeBeans})
	}
	return ps
}

// PayoutFeeBeans is the part of a withdrawal's Beans that its processing fee
// represents: beans × fee / gross, rounded down (0 when there is no fee).
func PayoutFeeBeans(beans, grossPaise, feePaise int64) int64 {
	if beans <= 0 || grossPaise <= 0 || feePaise <= 0 {
		return 0
	}
	return min(beans*feePaise/grossPaise, beans)
}
