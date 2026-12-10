# Razorpay website checkout: implementation report

Date: 10 Dec 2026 (revised after the independent review: four P2 and five P3 fixes, section 11). Status: **built and tested locally. Not committed, not deployed.** Nothing in production was changed: no environment variables, Secret Manager values, database records, Play Console settings or real-money payments.

## 1. Summary

The website app (`apps/web`, served at `/app/` on the Netlify site) now sells Diamonds through Razorpay Standard Checkout. This replaces the PayU form post and the simulated demo checkout.

The backend already supported the whole website lifecycle: orders on channel `web` that credit the pack's `direct_diamonds`, server-side verification, the webhook, polling, reconciliation and refunds. So no backend code, migration or new endpoint was needed. The work was:

- the website client;
- the CSP for Razorpay;
- 39 new web tests and 9 new Postgres integration tests.

The website uses the same Dashuri account and the same ledger wallet as the Android app. The Android app was not touched. It has no external link and no purchase CTA for the website.

## 2. Existing architecture reused (unchanged)

| Piece | Where | Role |
|---|---|---|
| Packs and prices | `commerce.diamond_packages`, `GET /v1/purchases/packages` | The 8 Economy V2 packs. The website shows `direct_diamonds` (63 D per ₹1). `direct_checkout` is present only while `RAZORPAY_WEB_CHECKOUT_ENABLED=true`. |
| Order creation | `POST /v1/purchases/orders` (Idempotency-Key required) | The server prices the pack and decides the Diamonds (`channel: "web"` → `direct_diamonds`). Rate-limited per user per hour. Returns only the **public** `key_id`. |
| Order status | `GET /v1/purchases/orders/{id}` | Owner only. An open order is re-checked with Razorpay server-to-server on every read. |
| Verification | `POST /v1/purchases/orders/{id}/verify` | Checks ownership, then that the order id matches, then the HMAC signature (a refusal is audited). Then it fetches the payment from Razorpay and credits only a **captured** payment with the exact amount and currency. An authorized payment is captured first. |
| Webhook | `POST /v1/webhooks/razorpay` | Signature check plus event-id replay protection. Same credit path. |
| Poll job | `poll-razorpay-orders`, every 10 min (Cloud Scheduler tick) | Re-checks open orders under 24 h old and credits captured ones. Expires older ones. |
| Ledger | `purchase_credit:razorpay:<orderId>` idempotency key | Exactly-once credit, whichever path (callback, webhook or poll) gets there first. |
| History | `GET /v1/purchases/history` | Web and Play purchases on one account. |
| Refunds and disputes | webhook plus staff tools | Reverse only unspent Diamonds; partial dashboard refunds are flagged. |
| Reconciliation | `recon-payments`, `recon-ledger` | Repairs a missed credit and checks ledger balance. |

## 3. New and changed components

All under `apps/web` unless noted.

| File | Change |
|---|---|
| `src/lib/types.ts` | Adds `GatewayOrder`, `CheckoutSuccess`, `PurchaseHistoryItem`, and `direct_checkout` on `PackageList`. PayU types removed. |
| `src/lib/api.ts` | Adds `createOrder(productId, idempotencyKey)`, `order(id)`, `verifyOrder(id, response, key)` and `purchaseHistory()`. `request()` now accepts a caller-chosen idempotency key. PayU methods removed. |
| `src/lib/razorpay.ts` (new) | Loads `checkout.js` from Razorpay on demand, once, with a **15 s timeout**. On failure or timeout it removes the tag, its handlers and the timer, so a retry starts clean and a late load does nothing (`CheckoutLoadError`). `openCheckout()` passes only server-issued values (public key, provider order id) and resolves `paid` or `dismissed` (with the last failure reason). |
| `src/lib/pendingOrder.ts` (new) | Remembers the last order id per user for 48 h in `localStorage`, so a refresh, a closed tab or a lost callback can find it again. It stores only the order id and never decides a credit. |
| `src/pages/Buy.tsx` | Wallet balance, then the 8 packs (Diamonds, ₹ price incl. GST, badge, bonus % compared with the smallest pack). Pay buttons appear only when `rails` includes `razorpay` **and** `direct_checkout` is present. Each attempt uses one idempotency key (`keepKeyAfter`). The key is **kept** after a network failure, a 5xx or `request_in_progress`, so the server replays the first order instead of making a second. It is **replaced** after a definitive refusal (4xx such as `too_many_orders` or `alternative_billing_required`), which the server stores for 24 h and would otherwise replay. Double submits are blocked by a synchronous guard plus disabled buttons. If a remembered order is **still open on the server** (e.g. UPI pending), a warning appears and paying again needs a "Pay again anyway" confirmation. Policy and support links are included. |
| `src/pages/BuyResult.tsx` | Reads the order from the server every 3 s for up to 2 min. Covers credited, failed, expired, open, closed-but-maybe-paid, and still-pending-after-the-wait (with "Check again" and an "added automatically" explanation). Keeps retrying through network errors and 5xx for up to 2 min. It **stops at once** on a definitive error (404 not found or not yours, 403, other 4xx except 408/429). It says "We'll keep checking" only while it really is checking. After stopping it offers "Check again", "Your purchases" and "Back to Buy Diamonds". A refund state is shown. |
| `src/pages/Purchases.tsx` (new) | Purchase history (web and Play) with state labels and order references. |
| `src/pages/Wallet.tsx`, `src/App.tsx` | "Purchase history" link; `/purchases` route. The `/buy/demo/:orderId` route is removed. |
| `src/pages/DemoCheckout.tsx` | **Deleted** (simulated outcomes). |
| `src/demo/DemoApi.ts` | The frontend-only demo now offers **no payment rail**: `createOrder` throws, and there are no orders and no simulated credit. |
| `src/styles.css` | Pack grid (two columns on phones), result banners. |
| `apps/website/src/headers.mjs` | `/app/*` CSP changes. Adds `script-src https://checkout.razorpay.com`, `frame-src https://api.razorpay.com https://checkout.razorpay.com` and `connect-src https://api.razorpay.com https://lumberjack.razorpay.com`. `form-action` changes from the PayU hosts to `'self' https://api.razorpay.com`. The static pages' strict CSP is unchanged. |
| `backend/internal/adapters/postgres/money_razorpay_web_checkout_integration_test.go` (new) | 9 lifecycle tests (section 7). |

## 4. Endpoints used by the website

No new endpoints. All of them sit behind the user's Firebase/Supabase-issued bearer token, through the Netlify `/api` proxy (same origin, no CORS).

- `GET /v1/purchases/packages`
- `GET /v1/wallet`
- `POST /v1/purchases/orders` `{product_id, channel:"web"}`
- `POST /v1/purchases/orders/{id}/verify` `{provider_order_id, provider_payment_id, provider_signature}`
- `GET /v1/purchases/orders/{id}`
- `GET /v1/purchases/history`
- Razorpay → `POST /v1/webhooks/razorpay` (already configured for the live account)

## 5. Lifecycle

1. The customer presses **Pay ₹X**. `POST /orders` runs with an idempotency key for this attempt. The server creates the Razorpay order for its own price and Diamonds.
2. The order id is remembered in `localStorage`. Razorpay `checkout.js` loads and opens with `key_id` and `provider_order_id`. Card, UPI and bank details go only into Razorpay's frame.
3. **Success callback:** the browser posts the triple to `/verify`. The server verifies the HMAC, fetches the payment, requires `captured` with the exact amount and currency (capturing an `authorized` one), and credits through the ledger once.
4. The browser goes to `/buy/result?order=…`, which shows the **server's** state and then the wallet.
5. **Independently**, the webhook and the 10-minute poll credit any captured payment the browser never reported. Whichever path comes first credits. The others see `credited` and do nothing.

| Case | What happens |
|---|---|
| Checkout closed | Result page with a "window was closed" message and a warning not to pay again while UPI is pending; it keeps polling (UPI may still complete); never shows success unless the server says credited. "Start a new payment" goes to Buy, which asks for confirmation while the order is still open. |
| Page refresh | The result page re-reads the server. The Buy page shows "check its status" for the remembered order. |
| Network loss or 5xx creating the order | Error shown. Retry reuses the same idempotency key, so the server replays the first order instead of making a second. |
| Definitive refusal creating the order (switched off, too many attempts) | Clear message. The next press uses a new key, so it is a fresh request, not a replay of the refusal. |
| Result page: order not found or not yours | Stops polling at once; never shows success; offers Check again and links back. |
| Network loss while checking | Error shown; polling continues. |
| Callback (verify) fails | Ignored on the client. The webhook or poll credits; the result page shows it. |
| Webhook first | Verify later returns `credited` and credits nothing more (tested). |
| Callback first | Webhook (even delivered twice) changes nothing (tested). |
| Duplicate attempts | Two orders. Only the paid one credits; the other expires unpaid (tested). Second clicks are ignored (synchronous guard) and buttons are disabled during an attempt. |
| Pending, then captured after the customer left | Poll credits it (tested). The "added automatically" message tells the customer this. |
| Failed attempt, then retry in the same Checkout | Order stays `created`; the later captured payment credits once (tested). |
| Script blocked, failed or slower than 15 s | "Razorpay's payment window didn't open, so no payment was started and you have not been charged" error; no navigation; the unopened order is not offered for recovery; retry starts a clean load. |
| Website checkout switched off server-side | No Pay buttons. If switched off between load and click, a clear message. |

## 6. Security

- **Entitlement is server-only.** The browser never sends an amount or Diamonds. The URL, `localStorage` and Razorpay's callback can never credit anything.
- Signature: HMAC-SHA256 of `order_id|payment_id` with the key secret, on the server only. The website only ever holds the **public** `key_id`.
- Amount, currency, status and ownership are each verified server-side. Someone else's order returns `not_found`. Another order's validly signed payment returns `order_mismatch`.
- Webhook: HMAC over the **raw request body** (`httpx.ReadRaw`, before any JSON parsing), compared in constant time (`subtle.ConstantTimeCompare`). Event-id replay protection (`BeginWebhook`; a missing id falls back to the body's SHA-256). A rejected signature logs only "signature rejected", never the body or secrets.
- Exactly-once crediting through the ledger idempotency key; the ledger stays balanced (tested).
- CSP allows only Razorpay's documented hosts; the strict static-page CSP is unchanged.
- Nothing payment-related is logged in the browser. `localStorage` holds only the Dashuri order id.

## 7. Tests

### New Go integration tests

Real Postgres with all migrations, least-privilege `api_service` role, fake Razorpay. All 9 **PASS**:

| Test | Covers |
|---|---|
| `TestWebCheckoutWebhookFirstThenCallbackCreditsOnce` | webhook-first, exactly once, ledger balanced |
| `TestWebCheckoutCallbackFirstThenWebhookCreditsOnce` | callback-first; the same event redelivered (same event id and body): one `finance.webhook_events` row, 2 attempts, credited once |
| `TestWebCheckoutPendingThenCapturedAfterCustomerLeft` | pending → captured via poll, re-poll is a no-op |
| `TestWebCheckoutFailedAttemptThenRetrySucceeds` | failed payment, retry on the same order |
| `TestWebCheckoutPaymentMethodsCreditTheSame` | UPI, card, netbanking (method recorded) |
| `TestWebCheckoutCurrencyMismatchNeverCredits` | wrong currency |
| `TestWebCheckoutOrderOwnershipAndMismatch` | cross-order replay (`order_mismatch`), another user's order (`not_found`) |
| `TestWebCheckoutDuplicateAttemptsCreditOnlyThePaidOrder` | duplicate orders, history |
| `TestWebCheckoutSameWalletAndRefund` | same wallet as Android; full refund via webhook: exactly one `purchase_reversal` entry for this purchase taking back exactly 70,490 Diamonds; a repeated refund event does not reverse twice; ledger balanced |

### Existing Go integration tests

These still cover the rest, unchanged:

- invalid or forged signature, unknown payment, failed payment, other user (`TestClientCallbackAloneNeverCredits`);
- incorrect amount (`TestAmountMismatchNeverCredits`);
- duplicate and replayed webhook (`TestWebhookSignatureAndReplay`);
- authorized → captured;
- exactly once across verify, webhook and poll;
- partial refund, lost dispute;
- reconciliation and ledger check;
- rate limit;
- web channel credits `direct_diamonds`, and the switch turns it off.

### New web tests (`apps/web/src/checkout.test.tsx`, 39)

All 8 packs with price and bonus; no payment when checkout is off or the rail is missing; success → verify → result; cancelled; callback failure; network loss with the same idempotency key; new key for a new attempt; double-submit blocked; script blocked; switched off mid-session; refresh recovery; result page for credited, failed, expired, pending → captured, closed-but-paid, timed-out with "Check again", network loss while checking, and forged URL; purchase history; pending-order memory; and the Checkout wrapper's option mapping and failure → dismiss.

Added after the review:

- the idempotency key lifecycle (kept after a network failure, a 5xx or in-progress; new after 429 or switched-off; new for another pack);
- a true double submit (two same-tick clicks plus a click on another pack, one order);
- the pending-UPI warning and confirmation, and a finished remembered order that is forgotten;
- a dismissed checkout end to end with no success text;
- 404 stopping polling at once, with recovery;
- network errors until the time limit, then stopping, with Check again;
- error classification;
- script loading: failure, 15 s timeout, cleanup of the handlers and timer, success clearing its timer, and a script without `Razorpay`.

`demo.test.ts` now asserts the demo takes no payments. The removed PayU tests were replaced by stronger Razorpay equivalents; the rupee-format test was kept.

### Full suite

See section 8.

## 8. Validation results

Re-run on 10 Dec 2026 on the final working tree, after the review fixes (section 11).

- `scripts/validate.sh` (with `LANG=en_US.UTF-8`; without it `initdb` refuses the locale) exited **0** and printed "All checks passed."
- The web app is not part of `validate.sh`, so its checks were run separately on the final files.

| Check | Result (from actual output) |
|---|---|
| Dart format | PASS: "Formatted 707 files (0 changed)" |
| Dart static analysis (`--fatal-infos`) | PASS: "No issues found!" |
| Dependency rules | PASS: "Dependency rules: OK" |
| Dart and Flutter tests | PASS: 20 suites, each "All tests passed!" (1,622 tests) |
| Go format (`gofmt -l`) | PASS: no files listed |
| Go vet | PASS: no output |
| Go tests with `-race` | PASS: 43 packages `ok`, 0 `FAIL` |
| Go build (`cmd/api`, `cmd/worker`) | PASS |
| Database migrations (throwaway Postgres 15, all migrations) | PASS: "All migration invariants passed." (only the usual idempotent `NOTICE … does not exist, skipping`) |
| Go integration (money) tests | PASS: 44 packages `ok`, 0 `FAIL`, including `internal/adapters/postgres` (all Razorpay, Play, ledger and refund tests, plus the 9 web checkout tests with the strengthened assertions; these 9 were also run alone with `-v`: 9/9 PASS) |
| Admin console: `tsc -b` and vitest | PASS: 9 files, 63 tests |
| Firebase SMS hook tests | PASS: pass 3, fail 0 |
| Web: `tsc -b` | PASS |
| Web: vitest | PASS: 5 files, 57 tests (39 checkout tests), on 3 consecutive runs |
| Web: production build (`vite build`) | PASS: "built in 589ms" |
| Website build and page/CSP check (`npm run check`) | PASS: "19 pages checked: links, titles, company details, CSP-safe markup, no secrets." The `/app/*` CSP was printed and checked by hand (section 3). |
| Web ESLint | Not run: `apps/web` has no ESLint config. This was already the case before this change. |

## 8a. Known limitations

- **No browser run against a real backend.** Checkout was tested with a fake Razorpay (Go) and a stubbed Checkout (web). A sandbox (test-key) run in a real browser needs a non-production deploy of the website pointed at a test-mode API. The production API uses live keys, so a real-browser test there means a real payment.
- Purchase history shows the latest 20 purchases (no "load more" yet).
- The result page polls for 2 minutes (or stops at once on a definitive error) and then asks the customer to "Check again". Crediting does not depend on it (webhook plus 10-minute poll).
- Razorpay Checkout's own UI (methods offered, retries inside the modal) is configured in the Razorpay dashboard, not in this code.

## 9. Implemented vs still needs production setup

**Implemented and tested locally:** everything in sections 3–7.

**Still needs production setup (none done, all need your approval):** items 1–4 below, then the deploy in section 10.

### Blockers and things to confirm before launch

1. **Razorpay website approval.** Live-mode Checkout runs only on the website registered with Razorpay. Confirm that the registered site is the one the app will be served from (`dashuri.netlify.app` today, or `dashuri.in` once DNS is moved; see `docs/infrastructure/DASHURI_DOMAIN_SETUP_PLAN.md`). Add the new domain in the Razorpay dashboard if it changes.
2. **Web app deploy mode.** The Netlify build must be a real build (`VITE_API_BASE_URL=/api`, `API_PROXY_TARGET=https://dashuri-api-…run.app`, Supabase vars) and not `VITE_DEMO`. Otherwise the demo shows no payments by design.
3. **Web sign-in.** The website signs in with the same phone account. Confirm Firebase phone auth on the web domain (Firebase authorized domains) before launch.
4. **No real-money test was run** (instruction). A ₹1 live test with `diamonds_40_test` from the website is recommended after deploy, with your approval, as was done for the app on 9 Dec.
5. **Google Play policy.** The Android app must not link to or mention website purchases (it does not). Keep it that way, per the dual-billing review in Stage G.

## 10. Deploy and rollback

The backend needs **no** deploy. Production already serves `/v1/purchases/orders` with `RAZORPAY_WEB_CHECKOUT_ENABLED=true` on revision 00036-laf.

**Deploy (each step only after your approval):**

1. Commit these changes on the release branch.
2. Build the website with the app: `apps/website`, `node build-with-app.mjs` with the production `VITE_*` and `API_PROXY_TARGET`. Check that `dist/_headers` has the Razorpay CSP.
3. Deploy to Netlify.
4. Smoke test: sign in, open Buy (8 packs), open Checkout and close it, check the result page.
5. With approval, run one ₹1 live payment and verify the credit, the history and the wallet in the Android app.

**Rollback:**

- **Website:** in Netlify, "Publish deploy" on the previous deploy (instant).
- **Payments only:** set `RAZORPAY_WEB_CHECKOUT_ENABLED=false` on Cloud Run. The website then hides the Pay buttons; open orders are still credited by the webhook and poll. This is a production change and needs your explicit approval, and it is against the current instruction not to disable web checkout, so it is for emergencies only.
- No database changes to revert.

## 11. Independent review and fixes (10 Dec 2026)

A review of the uncommitted diff found no P0 or P1 issues. These were fixed:

| Finding | Level | Fix |
|---|---|---|
| A definitive refusal kept the idempotency key, so the server replayed the stored refusal until reload | P2 | `keepKeyAfter` in `Buy.tsx`: the key is kept only after a network failure, a 5xx or in-progress, and replaced after a 4xx refusal. Tests cover it. |
| The result page polled 404s, said "We'll keep checking" after stopping, and had no recovery once stopped | P2 | `isDefinitive` in `BuyResult.tsx` stops at once. "We'll keep checking" shows only while checking. Check again, Your purchases and Back to Buy are offered. Tests cover it. |
| No timeout on loading `checkout.js` | P2 | 15 s timeout, cleanup of the tag, handlers and timer, `CheckoutLoadError`, a clean retry, and a "no payment was started" message. Tests cover it. |
| `apps/web/README.md` described PayU and the demo checkout | P2 | Rewritten for the Razorpay architecture and the public settings, with no secrets. |
| Starting another payment while UPI is pending | P3 | A warning on the result page, plus a server-checked warning and "Pay again anyway" confirmation on Buy. |
| The double-submit test did not click twice | P3 | Two same-tick clicks plus a click on another pack, with a synchronous guard (`running` ref) in the code. |
| Dismissed checkout was not proven to show no success | P3 | Result-page and end-to-end assertions. |
| The duplicate-webhook test used different event ids | P3 | Same event id and body; asserts one event row with 2 attempts. |
| The refund test did not check the ledger reversal | P3 | Asserts one `purchase_reversal` entry of exactly 70,490 Diamonds, no second reversal on a repeated event, and a balanced ledger. |

Left as P3 by choice:

- The browser does not compare Razorpay's success response with the order (the server does).
- `form-action 'self'` and the Razorpay `form-action`/`frame-src` entries may be broader than needed. Confirm in the first real-browser test.
- An abandoned `checkout.js` download that still finishes only sets `window.Razorpay`, which is harmless.
- A failed window-open creates an unpaid order that expires; it counts toward the hourly order limit.
