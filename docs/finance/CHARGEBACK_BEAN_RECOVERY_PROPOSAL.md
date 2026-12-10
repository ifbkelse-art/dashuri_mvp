# Chargeback Bean recovery: proposed policy

**Status: DECIDED 10 Dec 2026 (checklist #15 closed). The clawback is NOT built.** Founder's decision:
- Dashuri gives no automatic refunds. A customer who wants one contacts support with proof. When staff judge the request legitimate and the customer innocent, staff refund it: Razorpay from the admin console (Finance → Payments → Refund), Google Play from Play Console order management.
- Hosts are never touched: no Beans are taken back for any refund, chargeback or dispute, held or released.
- Dashuri takes the whole loss, including forced Google Play refunds and bank chargebacks. Unspent Diamonds are still removed automatically (section 1); spent Diamonds remain a recorded shortfall.
- The CA still confirms how the loss is booked (Q4).

The rest of this document is kept for history.

---

Previous status: PROPOSAL, updated 3 Dec 2026. Needed the founder's answers in section 5 before any code.
Written 2026-11-27 (founder: document only). Updated 3 Dec 2026: P7 is obsolete (the Free Call Card was removed), the Host Agreement already allows reversal (Q1), and section 5 gives recommended answers.

## 1. What the code does today

When Google Play refunds or charges back a Diamond purchase (RTDN `voidedPurchaseNotification` or the `poll-voided-purchases` job):

1. `purchases.ReversalAmount` removes only the customer's **unspent purchased Diamonds**, capped at the purchase size and excluding Diamonds committed to a live call. It posts `purchase_reversal`.
2. Diamonds already spent (on calls or gifts) are **not recovered**. The shortfall is recorded in `commerce.purchases.unrecovered_diamonds` and in the audit event `purchase.reversal_shortfall`.
3. The host who earned Beans from those spent Diamonds **keeps them**. The ledger template `ledger.BeanClawback` (held Beans → `sys_bean_clawed_back`, key `bean_clawback:<case id>`) exists, but nothing calls it.

The result is that Dashuri absorbs the full loss on a refunded purchase whose Diamonds were spent. A customer and host working together could exploit this: buy, spend on the friendly host, then charge back.

## 2. Proposed policy (for review)

| # | Proposal | Reason |
|---|---|---|
| P1 | Recover Beans only while they are still **on hold** (the 7-day hold). Never take available or paid-out Beans automatically. | The hold exists to absorb this risk. Taking released Beans would break the hosts' expectation of what they can withdraw. |
| P2 | Attribute spent Diamonds from the refunded purchase to calls and gifts **first-in-first-out** after the purchase time. Recover the Beans each of those entries created (at that entry's own rule-set version), up to the shortfall. | The ledger pools purchased Diamonds, so there is no direct link between a purchase and a spend. FIFO is deterministic and auditable. |
| P3 | Each recovery is one `bean_clawback` entry per (case, source entry), keyed `bean_clawback:<purchase_id>:<source_entry_id>`. The case is the reversed purchase. | Exactly once; reversible later by a dual-control adjustment. |
| P4 | Anything not recoverable from held Beans stays a **shortfall** for finance review, with no automatic negative balances. | Wallet accounts are non-negative by design (DB CHECK). |
| P5 | Notify the host in plain language ("Earnings from a refunded payment were reversed"), with the amount. | Transparency; required by the Host Agreement. |
| P6 | Repeated chargebacks: a staff review of the customer, and of the host if one host receives most of a refunded customer's spend. No automatic ban. | Fraud signal, with human judgment. |
| ~~P7~~ | ~~Free Call Card compensation is never clawed back.~~ Obsolete: the Free Call Card was removed on 3 Dec 2026. | |

## 3. Questions for the founder and the CA

1. ~~Is recovering held Beans compatible with the Host Agreement?~~ **Answered:** Host Agreement v1.1 (live on the website and in the app) already says: "If a caller's payment is refunded or charged back, or a call is found to break the rules, we may reverse the Beans earned from it." The Diamonds policy also says spent Diamonds are not removed from the customer, which matches section 1.
2. Hold-only (P1), or also recover released-but-not-withdrawn Beans?
3. Should gifts and calls be treated the same way? (Open gift decision 5.)
4. Who absorbs the residual shortfall, and how is it booked (bad-debt expense)?
5. Should the host see the refunded customer's identity, or only "a refunded payment"?

## 4. What implementation would need (once approved)

- A spend-attribution query (purchase → later `call_settlement`/`gift_send` entries), and the clawback step inside the same transaction as `ReversePurchase`.
- A `bean_clawback` caller, wallet.updated for the host, notification copy, and an admin view of the cases.
- Integration tests: held vs released Beans, partial recovery, replay, concurrent release job versus clawback.

Until then, behaviour stays as in section 1.

## 5. Recommendation (3 Dec 2026)

**When refunds reach us, and what the 7-day hold can catch**
- Customers can refund a Play purchase themselves within **48 hours**. Google support can refund later. Card chargebacks can arrive **weeks or months** later.
- The hold covers the first two. A late chargeback will usually find the Beans already released, and under P1 those stay a shortfall.
- Production today has 23 calls and no refunds, so the exposure is small. The rule matters most against the buy, spend on a friend, then refund pattern, which acts within days.

**Recommended answers**

| Question | Recommendation |
|---|---|
| Q2 Held only, or also released Beans? | **Held only** (P1). Hosts can trust that available Beans are theirs. Late chargebacks become shortfall plus the P6 review. |
| Q3 Calls and gifts the same? | **Yes.** Both are paid from the same Diamonds; a different rule would just move abuse to gifts. |
| Q4 Who absorbs the shortfall? | Dashuri, booked as a refund or bad-debt loss. **CA to confirm the entry.** The ledger already records it per purchase (`unrecovered_diamonds`). |
| Q5 Does the host see who refunded? | **No.** Show "Earnings from a refunded payment were reversed" with the amount and date. This protects the customer's privacy and avoids confrontation. |

**How it would ship**
- Behind a server flag `BEAN_CLAWBACK_ENABLED`, off by default. It runs inside the same transaction as the purchase reversal, using the section 4 work and tests.
- About one to two days of work.
- No app update is needed for the reversal itself. The host's Beans history already shows `bean_clawback` lines as "Beans reversed". The plain-language notification (P5) comes with the next app build.
