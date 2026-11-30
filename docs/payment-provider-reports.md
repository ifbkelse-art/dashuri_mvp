# Dashuri payment-provider reports (29 Nov 2026)

Legend: V = verified from an official page or your mailbox this session; U = unverified (my background knowledge, confirm before relying). No fees, settlement or reserve figures were verified for any provider; ask each in writing.

## Report 1: Provider landscape / qualification matrix
| Provider | Country | Indian merchants | Individual / sole prop | GSTIN | Company | Fit for credits + live video | Marketplace / payouts | Intl payments | Contact route | Status |
|---|---|---|---|---|---|---|---|---|---|---|
| PayU | IN | Yes (V) | Yes: bank proof + 2 govt proofs, Udyam accepted (V) | Not mandatory if 2 other proofs (V) | No (V) | Unknown, not asked yet | Unknown | Unknown | Existing MID 13861406; SMB sales sushant.gautam@payu.in (V, from their email) | Open, blocked on documents + website "Not live" |
| Paytm PG | IN | Yes | Proprietorship listed: PAN, ITR, utility bills (V, search summary) | U | No | Unknown | Unknown | U | Dashboard login needed | Blocked: needs your login |
| Easebuzz | IN | Yes (RBI PA) | Unknown | Unknown | Unknown | Unknown | Has payout / split products (U) | "Atlas" 30+ currencies (V, search) | sales@easebuzz.in | Emailed 29 Nov, auto-forwarded to a person who bounced; await reply |
| CCAvenue | IN | Yes | Has onboarding requisites page (V) | U | U | Unknown | U | Yes (U) | contact@ccavenue.com | Emailed 29 Nov |
| Razorpay | IN | Yes | Sole prop yes (V) | Needed only for some marketplaces (V) | No | Unknown | Route splits (V) | Needs approval (U) | Dashboard / support; no email found | Signed up only |
| Cashfree | IN | Yes | Unknown | Unknown | Unknown | Prod rejected earlier (memory) | Marketplace settlement, payouts (V) | U | Form | Rejected once |
| Stripe | US | Invite-only for intl (V) | Sole prop only, registered; individuals excluded (V) | U | No | Unknown | Connect limited in India (V) | Invite-only (V) | Sales | Not viable now |
| Paddle | UK | Yes (U) | Unknown | No | Unknown | Virtual currency/stored value restricted (V) | No | Yes | Support | Likely rejects |
| Lemon Squeezy | US | Yes (U) | Yes (U) | No | No | Marketplaces prohibited (V) | No | Yes | Support | Likely rejects |
| Adyen | NL | Yes (U) | Unlikely (U) | U | Probably | Live-streaming restricted (V) | Yes (U) | Yes | Form needs business-domain email (V) | Blocked |
| PayPal | US | Limited (U) | U | U | U | Live streaming needs pre-approval (V) | U | Yes | Sales | Not tried |
| Payoneer | US | Yes (V) | Yes (U) | No | No | It pays marketplace sellers, not collect credits (V) | Payouts to hosts (V) | Yes | Form | Payout candidate |
| Airwallex | SG/AU | India-registered companies (U) | Unlikely | U | Probably | Unknown | Marketplace split (V) | Yes | Form | Needs company |
| Rapyd | IL | Yes (V) | U | U | Probably | Unknown | Disbursements (V) | Yes | go.rapyd.net/india | Not tried |
| Mangopay, dLocal, Checkout.com, Nuvei, Worldpay, Juspay, Pine Labs, Zaakpay, Decentro, PhonePe PG, BillDesk, Mswipe, Worldline, NTT DATA, Braintree, 2Checkout, Mollie, Wise, Tipalti, Hyperwallet, PayPro Global, FastSpring | various | not researched | | | | | | | | Pending |
| Google Play Billing | US | Yes | Needs a Play account (memory: ~$25) | No | No | Already integrated and tested (memory) | No payouts; hosts paid separately | Yes | n/a | Fallback for credits |

## Report 2: Outreach tracker
| Provider | Contact | Source | Date | Status | Follow-up |
|---|---|---|---|---|---|
| Easebuzz | sales@easebuzz.in | easebuzz.in/grievance | 29 Nov | Sent; a bounce came from an auto-forward to a named person | 4 Dec |
| CCAvenue | contact@ccavenue.com | CCAvenue newsletter | 29 Nov | Sent | 4 Dec |
| Adyen | web form | adyen.com/contact/sales | 29 Nov | Blocked: needs business-domain email | n/a |
Replies checked 29 Nov: none.

## Report 3: Best options (realistic ranking)
1. Google Play Billing (credits): works today, tested, no entity needed beyond the Play account.
2. PayU (UPI, cards for India credit purchases): your application is open and the sole-prop path is documented.
3. Razorpay: sole props accepted; ask about category in writing.
4. Easebuzz: asked, awaiting reply.
5. CCAvenue: asked, awaiting reply.
6. Paytm PG: depends on your login and category answer.
7. Payoneer or similar for host payouts: later, needs verified hosts.
8. Cashfree: re-ask only if their position changes.
9. Airwallex / Rapyd: need a company.
10. Stripe: invite-only.

## Report 4: Rejections and restrictions
- Cashfree prod: rejected earlier (memory; reason not recorded here).
- Stripe India: invite-only, registered businesses, individuals excluded.
- Paddle: virtual currency / stored value restricted. Lemon Squeezy: marketplaces prohibited. Adyen, PayPal: live streaming restricted or pre-approval.
- Adyen form: business-domain email required.

## Report 5: Approval pipeline
- PayU: upload 2 govt proofs and fix website (see below).
- Easebuzz, CCAvenue: reply due; follow-up 4 Dec, then 15 Dec (max 3 emails).
- Paytm: you log in; I can then read the dashboard.

## PayU action plan (your task item 1)
- PayU lists UDYAM, trade licence, shop establishment, utility bill, ITR, GST as acceptable "additional government certificates" (V, their email). Sole prop needs bank proof + 2 govt proofs + PAN + address proof (V, docs.payu.in).
- Udyam registration is free and run only by udyamregistration.gov.in; the official page says it is Aadhaar-based, zero cost, and warns that private sites aren't authorised (V). Whether a pure app-development business qualifies and which activity code (NIC) to pick: choose a services code that truthfully matches software/platform services. Only you can do this step (Aadhaar OTP).
- A utility bill in your name is a second proof if Udyam is quick. A utility bill is a legitimate document you already have; do not use anyone else's.
- Website: PayU said "Website Not live" for dashuri.netlify.app. Your uncommitted apps/website changes (PayU_CHANGES.md) look aimed at this; deploy them, then respond via the dashboard.
- Be truthful in the PayU business description: digital credits used for paid live video, host earnings withdrawable. PayU may still decline the category; ask their SMB sales in the same thread.

## Report 6: Recommended payment architecture
- Collection: India users: PayU/Razorpay (UPI, cards) once approved, else Play Billing. Play Billing is the only route if gateways decline the category.
- Ledger: keep your own double-entry Diamonds/Beans ledger in Supabase (append-only; one row per purchase, spend, earn, refund, withdrawal).
- Reconciliation: daily job matches gateway/Play reports to ledger purchases.
- Platform revenue: recognised when Diamonds are consumed, not at purchase.
- Host earnings and payouts: manual or batched payouts after KYC, from a bank account in your name, until a payout provider approves. Withdrawal below tax thresholds; keep TDS records. Get a CA's view before launch.
- Refunds/disputes: gateway refunds credit back unspent Diamonds only; chargeback evidence from call logs.
- Fraud: velocity limits, device checks, withdrawal holds, existing moderation.
- KYC: PAN + bank verification for hosts before first withdrawal.
- Accounting: monthly export from ledger; GST questions for a CA.

## Report 7: Launch recommendation
Single most viable route: launch the closed test and first public release with Google Play Billing for Diamond purchases (already built and tested), in parallel get Udyam + utility bill into PayU to open UPI/cards for India, and pay hosts manually under your own bank account after KYC. Defer Stripe/Adyen/Paddle until you have a company. Before enabling real host payouts, confirm with a CA how withdrawable earnings and TDS/GST apply to you; this is a legal question I can't settle from searches. Google Play policy on virtual currency and live video must be checked against the current Payments policy; my search did not confirm it.
