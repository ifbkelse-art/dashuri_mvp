# Dashuri payments: Google Play Billing + Razorpay (user choice billing) + RazorpayX payouts

**Date:** 30 Nov 2026 · **Decision:** Approach B — Google Play Billing **and** Razorpay as the alternative billing system under Google Play's **user choice billing (India)**; RazorpayX for host payouts.
**Status:** implemented and tested locally; **not deployed**; no hosted migration applied; all new flags off. Google Play Billing (restored from git) works exactly as before.

> Google Play policy, enrollment and testing steps, with official sources: [`GOOGLE_PLAY_CONSOLE_MIGRATION_CHECKLIST.md`](GOOGLE_PLAY_CONSOLE_MIGRATION_CHECKLIST.md).

### Provider abstraction

```
PaymentProvider (per transaction, recorded on commerce.purchases.rail)
├── Google Play  — purchases.PlayDeveloperAPI   (adapter: adapters/googleplay)   rail google_play
└── Razorpay     — purchases.PaymentGateway     (adapter: adapters/razorpay)     rail razorpay
                   + purchases.PlayExternalTransactions (adapters/googleplay) reports each Razorpay sale to Google
PayoutProvider
└── RazorpayX    — payouts.PayoutProvider       (adapter: adapters/razorpay)
```

Every purchase records: provider (`rail`), product, amount (`price_paise`), currency, provider order id (`GPA.…` / `order_…`), provider transaction id (Play token hash / Razorpay payment id), status, verification time, Google report status (Razorpay), ledger entry (`credit_entry_id`), idempotency key (ledger key `purchase_credit:<token hash>` or `purchase_credit:razorpay:<order>`).

---

## 1. What was found (audit, 30 Nov)

| Area | Before | Reused / changed |
|---|---|---|
| Ledger (`backend/internal/modules/ledger`, `ledger.*` tables) | Double-entry, immutable, idempotency key per business event, non-negative user balances, daily `reconcile-ledger` job | **Reused as the source of truth.** Added 3 templates (`WithdrawalReleased`, `PayoutAttemptPaid`, `PayoutAttemptReversed`) and 2 entry types. |
| Purchases (`modules/purchases`) | Google Play verification + RTDN + voided-purchase poll; Cashfree order rail behind a flag | **Google Play kept** (removed and then restored verbatim from git for Approach B). Cashfree's server-created-order pattern generalised into a provider-neutral `PaymentGateway` port; Razorpay is the implementation, plus the Google Play user-choice reporting queue. Cashfree kept as a disabled legacy rail. |
| Credit transaction (`PurchasesRepo.CreditPurchase`) | One transaction: purchase row + `PurchaseCredit` entry + XP, exactly once | **Reused**, extended to lock and mark the gateway order in the same transaction. |
| Reversal (`ReversePurchase`, `ReversalAmount`) | Removes only unspent Diamonds; shortfall audited | **Reused** for Razorpay refunds and lost disputes. |
| Payouts (`modules/payouts`) | Withdrawal request reserves Beans (`available → payout_pending`); `PAYOUTS_ENABLED` off; placeholder batch provider port | **Kept the request path**; replaced the unused batch port with a per-payout `PayoutProvider`; added payout methods, review, attempts, webhooks, recovery, reconciliation. |
| Economy (`modules/economy`) | `PaiseForBeans`, `MinWithdrawalBeans` (₹500), package prices in `economy.diamond_packages` | **Unchanged.** No price, rate, commission or conversion was touched. |
| Admin console (`apps/admin`) | Finance page: ledger reconciliation + dual-control adjustments | Extended with Payments, Withdrawals, Payout methods, Reconciliation, Webhooks & audit. |
| Flutter (`packages/features/purchases`) | Play Billing (`in_app_purchase`) + Cashfree SDK | Play Billing kept (restored) and extended with `BillingChoiceMode.userChoiceBilling` (flag `DASHURI_USER_CHOICE_BILLING`, off); Cashfree SDK replaced by the Razorpay checkout, opened only after the user picks the alternative in Google Play's choice screen. |

## 2. Flows

### 2.0 Choosing the provider (Google Play renders the choice)

```
 App: Pay ─► Play Billing launchBillingFlow (user choice billing enabled)
                     │
          Google Play's user choice screen (Google renders it; India only)
              ┌──────┴───────────────┐
        Google Play             Alternative (Razorpay)
              │                       │
   Play purchase → token     UserChoiceDetails.externalTransactionToken
   POST /v1/purchases/google-play     user confirms state (Google needs it)
   server: Play Developer API          POST /v1/purchases/orders {channel: play_user_choice,
   verify → credit → consume                 external_transaction_token, billing_state}
              │                        Razorpay checkout → verify → credit  (2.1)
              │                        + report to Google within 24 h       (2.1a)
              └──────────┬────────────┘
                 same ledger (PurchaseCredit), same purchases table, provider recorded
```

Without user choice billing (flag off or user outside India) Play shows its normal sheet and only Google Play is used. A Razorpay order without a Google token is refused (`alternative_billing_required`) unless `RAZORPAY_WEB_CHECKOUT_ENABLED` is set for a website checkout; a token can be used once (`external_transaction_token_used`).

### 2.1 Diamond purchase (Razorpay Payments)

```
 App                          Dashuri API                                  Razorpay
 ───                          ───────────                                  ────────
 Pay ──POST /v1/purchases/orders {product_id} + Idempotency-Key──►
                              price from economy.diamond_packages
                              insert commerce.gateway_orders (created)
                              ──────────── POST /v1/orders (key secret) ──────►
                              ◄─────────── order_xxx (amount checked) ─────────
 ◄── {order_id, provider_order_id, key_id (public), amount} ──
 Razorpay checkout (key_id + order_xxx) ────────────────────────────────────►  customer pays
 ◄── success: payment_id, order_id, signature ───────────────────────────────
 ──POST /v1/purchases/orders/{id}/verify {ids, signature}──►
                              1. HMAC(order|payment, key secret) == signature?
                              2. GET /v1/orders/order_xxx/payments ──────────►
                                 captured & amount == order & INR?   (authorized → capture first)
                              3. ONE transaction: lock order, insert purchase,
                                 post ledger PurchaseCredit (key purchase_credit:razorpay:<order>),
                                 XP, mark order credited
 ◄── {state: credited, diamonds_credited} ──
                                                       Razorpay ──POST /v1/webhooks/razorpay──►
                              verify X-Razorpay-Signature, dedupe X-Razorpay-Event-Id,
                              re-fetch from the API, same idempotent credit
                              poll job every 10 min + daily reconciliation do the same
```

The checkout callback never credits anything. A forged, replayed or swapped callback is refused (signature) or credits nothing (no captured payment for this order). Three paths can credit (verify, webhook, poll/reconcile); the row lock and the ledger idempotency key make it exactly once. Tested with 15 concurrent attempts.

### 2.1a Reporting Razorpay sales to Google Play (user choice billing)

- When a `play_user_choice` order is credited, the **same database transaction** inserts a row in `commerce.play_alt_billing_reports` (due = payment authorization + 24 h). A credited sale can never lack its report.
- Request (stored, immutable): `originalPreTaxAmount` / `originalTaxAmount` in micros (GST-inclusive price split at `PLAY_ALT_BILLING_TAX_BPS`; pre-tax + tax always equals the amount paid), `transactionTime`, `oneTimeTransaction.externalTransactionToken`, `userTaxAddress {regionCode: IN, administrativeArea: <state>}`; `externalTransactionId` = Dashuri order id (unique, 1–63 chars).
- Sent at once after the credit, then by the `report-play-alternative-billing` job (every 5 min). Rows are claimed with `FOR UPDATE SKIP LOCKED`, so two workers never send the same report.
- Outcomes: success → **reported** (Google's response stored); `ALREADY_EXISTS` (a lost response) → GET → **reported**; 401/403/429/5xx/network → **retrying** with backoff 1, 2, 4 … 30 min; other 4xx → **failed** (a person fixes the cause and presses *Send again*, audited). Pending past 24 h → **overdue** (finance console, reconciliation finding, error log).
- Refunds (full or partial) and lost chargebacks of these orders queue a refund report (`fullRefund`, or `partialRefund {refundId, refundPreTaxAmount}`), sent only after the transaction report succeeded.
- A Razorpay sale counts as compliant only when its report is **reported**; until then it is visibly *pending/retrying/overdue/failed*.

### 2.1b Google Play purchases (restored)

Unchanged from the 24 Nov implementation: `POST /v1/purchases/google-play` with the token → Play Developer API `purchases.products.get` → checks product, account binding (obfuscated account id) and state → credit once (ledger key per token hash) → server-side consume; pending purchases wait for RTDN; refunds/chargebacks via RTDN (`/v1/webhooks/google-play/rtdn`) and the daily `poll-voided-purchases` job → `ReversePurchase` (unspent Diamonds only).

### 2.2 Refunds, disputes

- **Finance refund** (`POST /v1/admin/finance/payments/{order}/refunds`, finance role, reason required, idempotent): calls Razorpay; Diamonds move only when Razorpay reports the refund **processed**.
- **Full refund processed** (from Dashuri or the Razorpay dashboard) → `ReversePurchase`: removes the unspent Diamonds, records any already-spent amount as a shortfall (audit `purchase.reversal_shortfall`). Once per purchase.
- **Partial refund** → no automatic Diamond change; audited `gateway.partial_refund_review` and listed by reconciliation for a finance decision (use a dual-control ledger adjustment if needed).
- **Dispute (chargeback)** opened → recorded, order marked `dispute_state=open`, audited with the respond-by date. **Lost** → same reversal as a full refund. Won/closed → recorded.

### 2.3 Host payout (RazorpayX)

```
 Host earns Beans (call / gift settlement) → bean_held → 7-day release → bean_available
 Host adds payout method   PUT /v1/host/payout-method  (bank a/c + IFSC, or UPI id)
     → RazorpayX contact + fund account → fund-account validation (penny drop)
     → only last-4 / masked UPI stored; the account number is never stored or logged
 Finance checks the bank-registered name vs the KYC'd host   (payout method "verified")
 Host requests withdrawal  POST /v1/host/withdrawals  {beans}
     → checks: PAYOUTS_ENABLED, not restricted, host + KYC approved, verified method,
       one open withdrawal per host, MinWithdrawalBeans ≤ beans ≤ available
     → ONE transaction: ledger WithdrawalRequested (available → payout_pending)  [Beans reserved]
 Finance approves          POST /v1/admin/finance/withdrawals/{id}/approve
     → risk re-check (account active, KYC, verified method) → attempt row (new idempotency key)
     → RazorpayX POST /v1/payouts with X-Payout-Idempotency  (amount = PaiseForBeans − TDS)
 RazorpayX webhook / 15-min sync job (re-fetches the payout)
     processed → ledger PayoutAttemptPaid (payout_pending → sys_bean_paid_out); withdrawal paid
     failed/rejected/cancelled → withdrawal "attention" (Beans stay reserved)
     reversed (bank returned it) → ledger PayoutAttemptReversed (back into reservation); "attention"
 Finance on "attention":  retry (new attempt, new key)  or  release (ledger WithdrawalReleased → available)
 Finance reject before payout / host cancel while requested → WithdrawalReleased
```

Funds are reserved **at request time** (stricter than reserving at approval): a host can never spend or re-request Beans that are waiting for review. A lost create response is recovered by looking the payout up by reference and, if absent, re-sending with the **same** idempotency key (tested: one payout at the provider).

## 3. API

Customer (Supabase JWT, per-user rate limit):

| Method | Path | Notes |
|---|---|---|
| GET | `/v1/purchases/packages` | `rails: ["razorpay"]` when enabled |
| POST | `/v1/purchases/orders` | Idempotency-Key required; ≤ 20 orders/hour/user |
| GET | `/v1/purchases/orders/{orderId}` | owner only; re-checks an open order with Razorpay |
| POST | `/v1/purchases/orders/{orderId}/verify` | Idempotency-Key required |
| GET | `/v1/purchases/history` | own purchases, all rails |
| POST | `/v1/purchases/google-play` | Play token verification (restored) |

Host (`host` role): `GET/PUT /v1/host/payout-method`, `POST /v1/host/withdrawals`, `GET /v1/host/withdrawals`, `POST /v1/host/withdrawals/{id}/cancel`.

Finance console (view: `finance` or `admin`; **act: `finance` only**, Idempotency-Key, audited; nobody may act on their own purchase, withdrawal or payout method):

| Method | Path |
|---|---|
| GET | `/v1/admin/finance/summary?days=30` |
| GET | `/v1/admin/finance/payments` · `/payments/{orderId}` |
| POST | `/v1/admin/finance/payments/{orderId}/sync` · `/refunds` |
| GET | `/v1/admin/finance/withdrawals` · `/withdrawals/{id}` |
| POST | `/v1/admin/finance/withdrawals/{id}/approve` · `/reject` · `/retry` · `/release` · `/sync` |
| GET | `/v1/admin/finance/beneficiaries` |
| POST | `/v1/admin/finance/beneficiaries/{hostId}/review` |
| GET | `/v1/admin/finance/reconciliation` · `/webhooks` · `/audit` |
| GET | `/v1/admin/finance/purchases?provider=` (every Diamond credit, both providers) |
| GET | `/v1/admin/finance/play-reports?status=` (pending / retrying / reported / failed / overdue) |
| POST | `/v1/admin/finance/play-reports/{reportId}/retry` (failed reports; note required) |
| POST | `/v1/admin/finance/reconciliation/{itemId}/resolve` |

Webhooks (no user auth; signature checked in the handler):

| Path | Configure in | Events to tick |
|---|---|---|
| `POST https://<api-host>/v1/webhooks/google-play/rtdn` | Pub/Sub push subscription `play-rtdn-push` (existing) | Play RTDN (one-time product, voided purchases) |
| `POST https://<api-host>/v1/webhooks/razorpay` | Razorpay Dashboard → Account & Settings → Webhooks | `payment.authorized`, `payment.captured`, `payment.failed`, `order.paid`, `refund.created`, `refund.processed`, `refund.failed`, `payment.dispute.created`, `payment.dispute.won`, `payment.dispute.lost`, `payment.dispute.closed`, `payment.dispute.under_review`, `payment.dispute.action_required` |
| `POST https://<api-host>/v1/webhooks/razorpayx` | RazorpayX Dashboard → Settings/Developer Controls → Webhooks | `payout.queued`, `payout.pending`, `payout.initiated`, `payout.processed`, `payout.reversed`, `payout.failed`, `payout.rejected`, `payout.updated`, `fund_account.validation.completed`, `fund_account.validation.failed` |

Replay protection: Razorpay signs the body but not a timestamp, so replays are handled by (1) the unique provider event id in `finance.webhook_events`, (2) never trusting the payload (every event re-fetches the entity from the API), and (3) idempotent effects. Bad signatures get 401 and are not stored. Processing errors return 503 so Razorpay retries.

The OpenAPI contract (`api/openapi/dashuri.v1.yaml`) was updated; a test checks every path is mounted and authenticated.

## 4. Database (migrations `20261130000100_razorpay_payments_and_payouts.sql` and `20261130000200_play_user_choice_billing.sql`)

| Object | Purpose |
|---|---|
| `commerce.gateway_orders` | one row per checkout order; amount snapshot; state, refund and dispute state |
| `commerce.gateway_payments` | latest provider snapshot of every payment attempt, incl. fee and GST on fee |
| `commerce.gateway_refunds`, `commerce.gateway_disputes` | refunds (who asked, why) and chargebacks |
| `payouts.beneficiaries` (+ columns) | provider contact / fund account ids, masked details, validation result, bank-returned name, finance name review |
| `payouts.withdrawals` (+ statuses, columns) | review fields, fund-account snapshot, release entry; **unique open withdrawal per host** |
| `payouts.payout_attempts` | one row per provider attempt, own idempotency key, UTR, fees; one live attempt per withdrawal |
| `finance.webhook_events` | verified deliveries; payload immutable (trigger), no deletes |
| `finance.reconciliation_runs` / `_items` | daily runs and findings (an open finding is recorded once) |
| `ledger.journal_entries` check | adds `withdrawal_released`, `payout_reversed` |
| `commerce.purchases.rail` check | adds `razorpay` |
| `commerce.gateway_orders` (+ columns, 2nd migration) | `channel` (`play_user_choice` / `web`), `play_external_transaction_token` (unique), `billing_state`; a user-choice order must carry both |
| `commerce.play_alt_billing_reports` (2nd migration) | reporting queue: one transaction report per order, one refund report per refund; immutable request, status, attempts, next attempt, due time, Google response, errors; no deletes |

Historic Google Play and Cashfree rows are kept untouched. RLS forced; `api_service`/`worker_service` only; `reporting_readonly` read access.

**Not applied to the hosted Supabase project.** Apply it only when you approve (SQL Editor or `supabase db push`), before deploying a backend that uses it.

## 5. Jobs (`worker <name>`; schedule with Cloud Scheduler only when you approve the cost)

| Job | Suggested schedule | What it does |
|---|---|---|
| `poll-razorpay-orders` | every 10 min | re-checks open orders (< 24 h), credits captured ones, expires old ones |
| `reconcile-razorpay-payments` | daily 03:00 IST | last 3 days: Razorpay payments vs orders vs ledger; repairs missed credits/refunds; records findings |
| `sync-razorpayx-payouts` | every 15 min | re-reads open payout attempts and pending validations; re-sends lost creates with the same key |
| `reconcile-payouts` | daily 03:30 IST | attempts vs RazorpayX; **reserved Beans = open withdrawals** for every host; paid ⇒ ledger entry |
| `report-play-alternative-billing` | every 5 min | sends due Google reports (transactions, then refunds) with backoff; 24 h deadline |
| `poll-voided-purchases` (restored) | daily 04:00 IST | Play voided purchases (30 days) → reversal |
| `reconcile-ledger` (existing) | daily | ledger projection vs postings |

Each job exits quietly (`job skipped`) while its rail is off.

## 6. Configuration: what you must provide, and where

Never paste keys into chat, git, or the app. Put secrets in **Google Secret Manager** (project `dashuri-dev`, or the production project later) and reference them from Cloud Run (`infrastructure/cloudrun/api.service.yaml` has the commented block). Locally, put them in the git-ignored `backend/.env`.

| Variable | Secret? | Where you get it | Environment rule |
|---|---|---|---|
| `PLAY_PACKAGE_NAME`, `GOOGLE_APPLICATION_CREDENTIALS` | file is secret | existing service account (Play verification, reporting, FCM, Play Integrity) | unchanged |
| `PLAY_RTDN_AUDIENCE`, `PLAY_RTDN_SERVICE_ACCOUNT` | no | existing Pub/Sub push subscription | restored |
| `PLAY_ALT_BILLING_ENABLED` | no | — | `true` only after Google confirms enrollment |
| `PLAY_ALT_BILLING_TAX_BPS` | no | **your CA** (GST rate, e.g. `1800`) | required when the line above is true; startup refuses otherwise |
| `PLAY_SERVICE_FEE_BPS` | no | your Play fee rate | estimates in the finance console only |
| `RAZORPAY_WEB_CHECKOUT_ENABLED` | no | — | `false`: Razorpay only via Play's choice screen |
| `RAZORPAY_ENABLED` | no | — | `true` to accept Razorpay purchases |
| `RAZORPAY_KEY_ID` | no (public) | Razorpay Dashboard → Account & Settings → API Keys | `rzp_test_…` in development/staging, `rzp_live_…` **only** with `DASHURI_ENV=production` (enforced at startup) |
| `RAZORPAY_KEY_SECRET` | **yes** → `razorpay-key-secret` | shown once when you generate the key | same |
| `RAZORPAY_WEBHOOK_SECRET` | **yes** → `razorpay-webhook-secret` | you choose it when creating the webhook | different value per environment |
| `PAYOUTS_ENABLED` | no | — | `true` to open withdrawals |
| `RAZORPAYX_KEY_ID` | no | RazorpayX Dashboard → Developer Controls → API Keys | as above |
| `RAZORPAYX_KEY_SECRET` | **yes** → `razorpayx-key-secret` | same | as above |
| `RAZORPAYX_ACCOUNT_NUMBER` | no (config) | RazorpayX → My Account / current account number | — |
| `RAZORPAYX_WEBHOOK_SECRET` | **yes** → `razorpayx-webhook-secret` | you choose it | per environment |
| `PAYOUT_MODE` | no | — | `IMPS` (default) / `NEFT` / `RTGS` |
| App: `DASHURI_IN_APP_PURCHASES` | no | `apps/mobile/config/*.json` | `true` (default); kill switch for all Buy buttons |
| App: `DASHURI_USER_CHOICE_BILLING` | no | `apps/mobile/config/*.json` | `false` until enrollment; then `true` |
| Admin console | — | `apps/admin` env as before | no new variables |

Removed: app flag `DASHURI_CASHFREE_ENABLED` (Cashfree SDK no longer in the app).

Suggested separation: test keys in `dashuri-dev` (development and staging), live keys only in a production project/service. Each Razorpay webhook (test and live mode are configured separately in the dashboard) gets its own secret.

## 7. Money accounting

- **Ledger (source of truth):** Diamonds and Beans only, as before. Purchase credit, call/gift consumption, Bean hold/release, withdrawal reservation, payout, payout reversal, release, refunds/chargebacks (reversal) are all journal entries with idempotency keys.
- **Per provider:** the finance overview separates Google Play sales, Razorpay user-choice sales and (if ever enabled) web sales; Razorpay fees are actual (from Razorpay); Google's service fees are **estimates** from `PLAY_SERVICE_FEE_BPS` (Play Billing) and that rate minus 4 points on the pre-tax amount (user choice), to be reconciled with Google's invoices.
- **INR facts:** gross collected, Razorpay fee, GST on fee, refunds, disputes, payout amount, payout fee and GST, UTR are stored in the provider tables and summarised in the finance overview and reconciliation runs. They are **not** posted as INR double-entry journals yet: platform revenue recognition, GST on the Diamond sale, and TDS on host payouts need your CA's rules first. When those are decided, INR postings can be added from these tables without changing the flows.
- **TDS:** withdrawals carry `tds_paise = 0`. The payout amount is `PaiseForBeans(beans) − tds_paise`. Do not open payouts to the public before the CA decides the TDS section (194-O / 194J / 194C …) and rate.

## 8. Security controls (summary)

Server-side order creation and pricing · signature verification (checkout + both webhooks, constant time) · capture verified with the API before any credit · exact amount and currency checks · idempotency at HTTP (Idempotency-Key), ledger (unique keys) and provider (`X-Payout-Idempotency`, order receipt) levels · row locks for credits, withdrawals, attempts · one open withdrawal per host and one live attempt per withdrawal (DB unique indexes) · no secrets in the app or logs; account numbers never stored · live/test key separation enforced at startup · finance role for every money action, no self-dealing, mandatory reasons, append-only audit (`audit.events`) and immutable webhook log · order-creation rate limit (20/h/user) and payout-method change limit (3/day) on top of the per-user API rate limit · purchases refused for minors and restricted accounts.

## 9. Tests run (30 Nov, after the Approach B changes)

| Suite | Result |
|---|---|
| Backend `go vet` (with and without `integration` tag), unit tests | pass |
| Backend integration (real Postgres + all 21 migrations) **with `-race`**: restored Play tests (credit once under concurrency, other-account token, pending → RTDN, voided reversal, consume retry …), Razorpay purchase tests, payout tests, and 7 new user-choice tests: token required / single use / program switch; credited once + reported with exact amounts, state and token; Google outage → retry → lost response recovered; rejected → failed → overdue → finding → finance retry; partial refund, full refund (waits for the transaction report) and lost chargeback reported; Play + Razorpay concurrently into one ledger with provider shown | pass (48 tests in the money package) |
| Google Play client unit test for `externalTransactions` (paths, body, 409/400/503 mapping) | pass |
| Admin console: 52 vitest tests (incl. Google reports retry, credits by provider, report on payment detail), `tsc`, `vite build` | pass |
| Flutter: `flutter analyze apps/mobile packages` | no issues |
| Flutter tests: purchases 76 (Play flow restored + user-choice: choice → state → token order → server verdict; Play's cancel ignored after the choice; idempotent retries; billing choice mode set once), navigation, core, wallet, free_call, discovery, profile, video_call, host, apps/mobile | pass |
| `flutter build apk --release` (R8) | builds; `com.android.vending.BILLING` present; Play Billing library, user-choice callback and Razorpay classes present |

### Earlier run (before Approach B)

| Suite | Result |
|---|---|
| Backend unit (`go test ./...`), incl. Razorpay adapter (OpenSSL known-answer HMAC), config, ledger templates, OpenAPI route contract | pass |
| Backend integration (`scripts/test-backend-integration.sh`, real Postgres + all 20 migrations): 11 Razorpay purchase tests (concurrency 15→1 credit, forged signature, uncaptured, authorized→capture, amount mismatch, webhook signature/replay/immutability, full refund with shortfall, partial refund flagged, lost dispute, reconciliation repair, rate limit) and 8 payout tests (happy path, no account number stored, failed→retry with new key, reversed→release, lost create response, concurrent requests/approvals, reject/cancel, validation failure, disabled) plus every existing suite | pass |
| Admin console (`vitest`, 49 tests incl. 9 new finance tests; `tsc`; `vite build`) | pass |
| Flutter `flutter analyze apps/mobile packages` | no issues |
| Flutter tests: purchases (45), navigation, core, wallet, free_call, discovery, profile, video_call, host, apps/mobile | pass |
| `flutter build apk --release` (R8) | builds; BILLING permission gone; Razorpay classes kept |

Not tested: a real Razorpay test-mode payment, real webhooks and RazorpayX payouts (no keys were used, by design). Do this next in test mode (section 11).

## 10. Blockers (Razorpay / RazorpayX / compliance)

| # | Blocker | Who | Notes |
|---|---|---|---|
| B1 | **User choice billing enrollment** (account + app opt-in, terms, payments profile, PCI DSS, logos) | you | Checklist steps 4–7. Nothing switches on before Google's confirmation email. |
| B1a | **GST rate for Google's report** (`PLAY_ALT_BILLING_TAX_BPS`) | CA | The server refuses to enable reporting without it. |
| B2 | Razorpay **category approval** for a live-video, virtual-currency business | Razorpay | KYC is approved; confirm in writing that "virtual currency for paid 1:1 video calls" is an accepted category (Razorpay lists dating as high-risk). Keep the business description identical on the website, Razorpay and Play. |
| B3 | Razorpay **website/app review** and **settlement bank account** | you | Dashboard → Account & Settings: activation status, website verified, settlement account added. |
| B4 | **Live API keys** not generated | you | Generate test keys first; live keys only after B2/B3. |
| B5 | **RazorpayX activation** (current account / RazorpayX Lite, business KYC) | you / Razorpay | Payout APIs need an activated RazorpayX account with funds. Payroll is the wrong product for hosts. |
| B6 | **RazorpayX IP allowlist** is mandatory for live payout APIs (contacts, fund accounts, validations, payouts) | you | Cloud Run has no fixed outbound IP. Needs Serverless VPC Access + Cloud NAT with a reserved static IP: **this costs money every month** (NAT gateway hours + IP). Ask/approve first. Alternative: run payouts from a small fixed-IP host, or keep payouts manual (bank bulk upload) until volume justifies it. |
| B7 | **Fund account validation fees** (penny drop is charged per check) | you | Plus payout fees + GST per payout. Budget for it. |
| B8 | **TDS / GST** treatment of host payouts and Diamond sales | CA | Blocks opening payouts to the public (section 7). |
| B9 | **Address mismatch** (GST/Udyam Ayakudi vs website Palani) | you | Gateways compare these; still open from the handover. |
| B10 | Hosted migration + backend deploy not done | you approve | Standing rule: no deploys from the dirty tree, no hosted migrations without approval. |

## 11. Production deployment sequence (Approach B)

1. You: Play Console steps 3–7 of the checklist; wait for Google's onboarding email.
2. You: Razorpay test keys + test webhook; CA: GST rate.
3. With your approval: apply both 2026-11-30 migrations to the hosted dev DB; commit; build the API image from that commit; deploy to dev with `RAZORPAY_ENABLED=true` (test keys), `PLAY_ALT_BILLING_ENABLED=true`, `PLAY_ALT_BILLING_TAX_BPS`, RTDN vars unchanged; schedule `report-play-alternative-billing` (5 min) and `poll-razorpay-orders` (10 min).
4. Build 6 with `DASHURI_USER_CHOICE_BILLING=true`, upload to Closed testing; run checklist section 9 with licence testers in India.
5. After Razorpay live activation: production project/service with `DASHURI_ENV=production`, live Razorpay keys and webhook, same Google flags; daily reconciliation jobs; watch *Google reports* daily.
6. Promote the app to production only after steps 1–5 pass.

## 11a. Earlier switch-on notes

**Payments, test mode (safe, free):**
1. Razorpay Dashboard → switch to **Test Mode** → API Keys → Generate. Put the secret in Secret Manager (`razorpay-key-secret`), never in chat.
2. Test Mode → Webhooks → add `https://<dev-api-host>/v1/webhooks/razorpay`, choose a secret (`razorpay-webhook-secret`), tick the events in section 3.
3. Approve: apply the migration to the hosted dev DB; commit; build the API image from that commit; deploy with `RAZORPAY_ENABLED=true` and the test key.
4. Run a test purchase through Google Play's choice screen on a Play-installed tester build with `DASHURI_USER_CHOICE_BILLING=true` (checklist section 9). Use Razorpay test cards/UPI. Check: Diamonds credited once, webhook row `applied`, finance console shows fee, refund works, `worker reconcile-razorpay-payments` shows 0 findings.

**Payments, live:** after B1–B4: live keys + live webhook (separate secret), `DASHURI_ENV=production` service, enable the poll and reconciliation jobs, then go live (see section 11).

**Payouts:** after B5–B8: RazorpayX test mode keys + webhook → `PAYOUTS_ENABLED=true` in dev → host adds a test bank account → finance reviews name → request → approve → simulate processed/failed/reversed in RazorpayX test mode. Then the static-IP setup (B6), live keys, enable `sync-razorpayx-payouts` and `reconcile-payouts`, and the app flag `DASHURI_PAYOUTS_ENABLED=true`.
