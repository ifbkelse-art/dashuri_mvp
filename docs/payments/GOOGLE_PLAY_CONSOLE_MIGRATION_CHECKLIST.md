# DASHURI — GOOGLE PLAY CONSOLE MIGRATION CHECKLIST

**Approach B: Google Play Billing + Razorpay through Google Play's user choice billing (India).**
**Date:** 30 Nov 2026 · **App:** `com.bkenterprises.dashuri` · **For:** the founder, who makes every Play Console change personally. Nothing here was changed automatically.

> This replaces the earlier Approach A version (consumption-only app). **If you already deactivated the six Diamond products while following that version, reactivate them** (step 3).

---

## 0. Policy research (official Google sources, read 30 Nov 2026)

| Question | Finding | Source |
|---|---|---|
| Is a third-party gateway allowed for Diamonds in the Play app? | Only through an enrolled alternative billing program. Virtual currency sold in-app is a digital good that must use Play Billing unless Section 8 (alternative billing) or 9 applies. | Payments policy, Sections 2, 4, 8: [support.google.com/…/answer/9858738](https://support.google.com/googleplay/android-developer/answer/9858738); FAQ: [answer/10281818](https://support.google.com/googleplay/android-developer/answer/10281818) |
| Which program for India? | **User choice billing — India**: an alternative billing system **alongside** Google Play's billing. "Alternative billing only" (no Play option) is listed for the EEA only. | [answer/13306652](https://support.google.com/googleplay/android-developer/answer/13306652), [answer/13821247](https://support.google.com/googleplay/android-developer/answer/13821247) |
| Is Dashuri eligible? | Program eligibility: "Gaming & non-gaming mobile or tablet apps with users in India." Dashuri is a non-gaming mobile app with users in India. Enrollment is per developer account, then per app. | answer/13821247 |
| Mandatory APIs | Client: Play Billing Library **5.2+** with `enableUserChoiceBilling(UserChoiceBillingListener)`; Dashuri's plugin uses Billing Library 9.1.0. Server: Google Play Developer API **externalTransactions** (create, refund, get). Manual reporting "is being sunset". | [developer.android.com/…/alternative](https://developer.android.com/google/play/billing/alternative), [/alternative-billing-with-user-choice-in-app](https://developer.android.com/google/play/billing/alternative/alternative-billing-with-user-choice-in-app), [/alternative/backend](https://developer.android.com/google/play/billing/alternative/backend) |
| Required choice screen | **Google Play renders it.** On `launchBillingFlow`, if the user's Play country is supported, Play shows the user choice UX (app icon, name, payment-method image). Dashuri must not draw its own. | /alternative, /alternative-billing-with-user-choice-in-app |
| How transactions are reported | `POST …/applications/{package}/externalTransactions?externalTransactionId=…` with `originalPreTaxAmount`, `originalTaxAmount` (Price: `priceMicros` string, `currency`), `transactionTime` (RFC 3339), `oneTimeTransaction.externalTransactionToken`, `userTaxAddress.regionCode` and, **for India, `administrativeArea`** (state, from a fixed list of 38 values). Refunds: `…/externalTransactions/{id}:refund` with `fullRefund` or `partialRefund {refundId, refundPreTaxAmount}`. Scope `androidpublisher`. Quota 1,200 requests/minute. | [externaltransactions API reference](https://developers.google.com/android-publisher/api-ref/rest/v3/externaltransactions) |
| Reporting deadline | **Within 24 hours** of the payment being authorized. | answer/13306652, /alternative-billing-with-user-choice-in-app |
| Service fee | Google's service fee **reduced by 4 percentage points** on alternative-billing transactions (e.g. 15% → 11%); Google invoices it. Transactions through Play Billing pay the normal fee. | answer/13306652 |
| Other obligations | Certify **PCI DSS** compliance; give users a way to report fraudulent transactions; payment-method logos (192dp × 20dp PNG, transparent, up to 5); subscription management URL only if subscriptions are sold (Dashuri sells none). | answer/13306652, /alternative |
| Virtual-currency limits | Diamonds may be used only inside Dashuri (Section 5) — true today. No rule found that excludes virtual currency from user choice billing. | answer/9858738 |
| Dashuri-specific policy risks | Unrelated to billing but still open: paid live video with hosts can be read against Play's sexual content / "compensated" policies; keep listing, moderation and terms consistent. The Data safety form must reflect the Razorpay SDK (section 6). | earlier audit `docs/finance/dashuri_monetization_audit_report.md` |

Not found in Google's pages (verify in the Console during enrollment): the lifetime of an external transaction token; exactly which Play Console permission the service account needs for `externalTransactions` (see step 7).

## 1. How Dashuri implements it (so the Console matches the code)

1. User taps **Pay** → the app calls Play Billing's purchase flow with user choice billing enabled.
2. **Google Play shows its choice screen.**
   - *Google Play* chosen → normal Play purchase → server verifies the token with Google → Diamonds credited once → consumed. Refunds/chargebacks arrive by RTDN and the daily voided-purchases poll.
   - *Alternative* chosen → Play gives the app an `externalTransactionToken` → the app asks the user's **state** (Google requires it) → the server creates a Razorpay order **carrying the token** → Razorpay checkout → server verifies the signature and the capture with Razorpay → Diamonds credited once, and in the **same database transaction** a report is queued → the server reports to Google immediately; the `report-play-alternative-billing` job retries (1, 2, 4 … 30 min) until done; anything not reported in 24 h shows as **overdue** in the finance console, and Google rejections show as **failed** for a person to fix and re-send.
3. Refunds and lost chargebacks of Razorpay purchases are reported to Google too (after the transaction report).
4. Both providers credit the **same ledger**; the finance console shows the provider of every credit.

Switches (all OFF/false today): app `DASHURI_USER_CHOICE_BILLING`, server `PLAY_ALT_BILLING_ENABLED`, `RAZORPAY_ENABLED`. Google Play Billing works without any of them.

## 2. Current configuration audit

| Item | State (from project records, 30 Nov) | Action under Approach B |
|---|---|---|
| 6 one-time products `diamonds_4000` … `diamonds_290000` (India) | Active (unless you deactivated them for Approach A) | **Keep active** (reactivate if needed) |
| Closed testing – Alpha | 0.1.0 (4) in review; 0.1.0 (5) built locally; **0.1.0 (6) built 1 Dec** (`apps/mobile/build/export/dashuri-0.1.0+6.aab`, commit `dfcff5f`, `DASHURI_USER_CHOICE_BILLING=true`, same flags and upload key as build 5) | **Build 6 will not be released (founder, 1 Dec).** Razorpay ships in **production v1**; build that release with `DASHURI_USER_CHOICE_BILLING=true` after Google's onboarding email (step 4.7). |
| Licence testers | configured | Keep; use for testing (step 9) |
| Service account `dashuri-play-verifier@…` | View financial data + Manage orders | **Keep** (it verifies Play purchases and will report external transactions) |
| RTDN topic `play-rtdn`, push `play-rtdn-push`, job `dashuri-poll-voided` | live in `dashuri-dev` | **Keep** (Play refunds/chargebacks) |
| Alternative billing enrollment | not started | Steps 4–6 |
| Payments profile | exists (Play payouts) | Confirm in step 4 |

## 3. Keep (or restore) the Play products

Play Console → *Dashuri* → **Monetize with Play → Products → One-time products**. All six products must show **Active**, available in **India**, prices matching the server catalogue (₹99, ₹299, ₹599, ₹1,199, ₹2,999, ₹5,999). If any is inactive, open it → **Activate**.

## 4. Enroll the developer account in user choice billing (India)

1. Play Console (account level, not inside the app) → **Settings → Alternative billing** (Google's help names the path *Manage account → Play apps settings → Monetization settings → Alternative billing*; the left menu label can differ slightly).
2. Choose the **User choice billing** program and select **India** as the market.
3. Read and **accept the alternative billing Terms of Service** (account owner must accept).
4. **Payments profile**: confirm the profile linked to the developer account (the one that receives Play payouts and will be invoiced for the alternative-billing service fee); add GST details if asked. Make the legal name and address match your GST registration (the Ayakudi address mismatch is still open).
5. **PCI DSS**: certify compliance. Razorpay is the PCI DSS-certified processor; Dashuri never stores or sees card data (the Razorpay checkout handles it). Keep Razorpay's PCI attestation (request it from Razorpay support) with your records.
6. **Fraud / support contact**: give the channel where users report fraudulent alternative transactions (e.g. the in-app Help & support and `contact.dashuri@gmail.com`; the website "Contact" page).
7. Submit. Google emails when onboarding is complete. **Do not enable anything in the app or server until that email arrives.**

## 5. Opt Dashuri in and configure its alternative billing

1. Same page → **Apps** → select **Dashuri** → **Opt in**.
2. **Payment method logos** (shown on Google's choice screen): upload up to 5 PNGs, **192dp × 20dp, transparent background** — e.g. one combined "UPI · Cards · Net banking" image, or the UPI and RuPay/Visa marks if you have the right to use them. Use Razorpay's brand-asset terms for any Razorpay logo. I can prepare a neutral text image if you want.
3. Subscription management URL: not needed (Dashuri sells no subscriptions).
4. Save.

## 6. Required declarations (Policy and programs → App content)

- **Data safety**: add for the Razorpay alternative: *Financial info → User payment info* (collected and processed by a payment service provider, required, for payments and fraud prevention) and *Device or other IDs* (Razorpay SDK fraud checks). Keep *Purchase history* (Dashuri stores purchases on both providers). Hosts' bank/UPI details (RazorpayX) → *User payment info* for payouts when payouts open. Note the Razorpay SDK adds the normal permission `READ_BASIC_PHONE_STATE`.
- **Financial features**: still most likely *"My app doesn't provide any financial features"* (buying an in-app currency is not a listed financial feature). Revisit when host payouts open (see `RAZORPAY.md`).
- **Ads, Content rating, Target audience (18+)**: unchanged.
- **Store listing**: you may mention both payment options; keep prices out of the listing text. Do not link to an external purchase page.
- **Terms, refund and privacy pages** (website): state that purchases can be made with Google Play or with Razorpay; that Razorpay purchases are refunded by Dashuri (Google does not handle them); and name Razorpay as a payment processor. Required for clear user disclosure; I can draft the text.

## 7. API access for reporting

The server reports with the same service account that already verifies Play purchases (`GOOGLE_APPLICATION_CREDENTIALS`, scope `androidpublisher`).
- Play Console → **Users and permissions** → `dashuri-play-verifier@…` → keep **View financial data** and **Manage orders and subscriptions** for Dashuri. If the first report returns HTTP 403, this is where the missing permission is granted (Google's pages don't name the exact permission; the finance console shows the error text).
- Google Cloud project `dashuri-dev`: **Google Play Android Developer API** stays enabled (it is).

## 8. Server and app switches (my side, after your enrollment email)

| Switch | Where | Value |
|---|---|---|
| `PLAY_ALT_BILLING_ENABLED` | Cloud Run env | `true` |
| `PLAY_ALT_BILLING_TAX_BPS` | Cloud Run env | GST rate in basis points **confirmed by your CA** (e.g. `1800`); used to split the GST-inclusive price into pre-tax + tax for Google's report |
| `PLAY_SERVICE_FEE_BPS` | Cloud Run env | your Play service fee rate (e.g. `1500`) — only for fee estimates in the console |
| `RAZORPAY_ENABLED` + keys | Secret Manager / env | test keys first (see `RAZORPAY.md`) |
| `DASHURI_USER_CHOICE_BILLING` | app build config | `true` — **done in build 6 (1 Dec)** |
| Job `report-play-alternative-billing` | Cloud Scheduler | every 5 min (small cost — approve first) |

## 9. Testing requirements

1. Internal or closed testing track, **licence tester** accounts whose Google Play country is **India**.
2. Install build 6 (with `DASHURI_USER_CHOICE_BILLING=true`) **from Play** (sideloaded APKs cannot use Play Billing).
3. Server in **Razorpay test mode** with `PLAY_ALT_BILLING_ENABLED=true`.
4. Buy a pack → Google's choice screen must appear:
   - choose **Google Play** → licence-test purchase → Diamonds once → "Diamond credits" shows *Google Play*;
   - choose the **alternative** → state sheet → Razorpay test checkout → Diamonds once → "Google reports" shows the transaction **Reported** (Google marks licence-tester reports as test purchases).
5. Refund the Razorpay test purchase in the finance console → refund report **Reported**.
6. Force a failure (wrong tax rate or revoked permission) → report shows **Retrying/Failed** → fix → **Send again**.
7. Check the `reconcile-razorpay-payments` run shows no open findings.

## 10. Review and submission

- Upload build 6 to **Closed testing – Alpha**; release notes: "New: choose Google Play or UPI/cards/net banking (Razorpay) when buying Diamonds."
- The app keeps `com.android.vending.BILLING` (Play Billing is still used).
- Google reviews the release as usual; enrollment itself is reviewed in the alternative billing onboarding. Do not promote to production before steps 4–9 pass.

## 11. Fees and reporting obligations (ongoing)

- Play Billing purchases: Google's normal service fee, paid out by Google on its schedule (the ~45-day cycle you mentioned).
- Razorpay purchases: money settles through Razorpay (days); Google **invoices** its fee (normal rate − 4 points) on the reported transactions — budget for it monthly.
- Every Razorpay transaction from the app **must** be reported within 24 h; refunds too. Watch *Finance → Google reports* daily; overdue and failed reports also appear in reconciliation.
- Razorpay fees (and GST on them) are separate; both appear in the finance overview. Google fees shown there are **estimates** — reconcile against Google's invoices.

## 12. What must happen before production

- [ ] Steps 3–7 done; Google's onboarding-complete email received.
- [ ] Razorpay live activation: category approval, website review, settlement account, live keys (see `RAZORPAY.md`).
- [ ] CA confirmed the GST rate used for reporting and the GST/TDS treatment overall.
- [ ] Hosted DB migrations applied (two files dated 2026-11-30) and the API deployed from a commit — with your approval.
- [ ] Scheduler jobs on: `report-play-alternative-billing`, `poll-razorpay-orders`, `reconcile-razorpay-payments`, `poll-voided-purchases`.
- [ ] Section 9 tests pass on a Play-installed build.
- [ ] Terms/refund/privacy updated on the website.

## 13. Final verification checklist

- [ ] Six products active in India.
- [ ] Account enrolled: User choice billing, India; terms accepted; payments profile confirmed; PCI DSS certified; fraud contact set.
- [ ] Dashuri opted in; logos uploaded (192dp × 20dp PNG).
- [ ] Service account permissions kept; first report not rejected with 403.
- [ ] Data safety and Financial features saved.
- [ ] On a Play-installed tester build: Google's choice screen appears; both choices credit Diamonds once; provider shown correctly in the console.
- [ ] Razorpay purchase → Google report *Reported* within minutes; refund → refund report *Reported*.
- [ ] No overdue or failed reports; reconciliation clean.
- [ ] Website terms mention both payment options and who refunds what.
