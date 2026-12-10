# Google Play Billing-only mode (Stage G, 10 Dec 2026)

**Founder decision (10 Dec 2026):**
- Dashuri uses Google Play Billing exclusively for buying Diamonds on Android.
- Razorpay is **disabled, not deleted**.
- Alternative payments will be reconsidered after a D-U-N-S number and Google Play organisation-account eligibility.

This document maps the payment flows. It explains how the mode is enforced and how to reverse it.

## 1. Payment architecture (as found)

| Path | Entry point | Who enforces | Play-only state |
|---|---|---|---|
| **Android, Google Play** | `PurchaseBloc` → `in_app_purchase` → `POST /v1/purchases/google-play` | Server: `VerifyGooglePlayPurchase` | **Active** |
| Android, Play late events | RTDN `POST /v1/webhooks/google-play/rtdn`, job `poll-voided-purchases` | Server | Active (pending→credited, refunds/voids reversed) |
| Android, direct Razorpay | `PurchaseDirectSelected` (`directCheckout`) | App: only `development` debug builds. Server: `RAZORPAY_WEB_CHECKOUT_ENABLED` | Off: release builds never show it; the server refuses it |
| Android, Razorpay via user choice billing | `PurchaseAlternativeBillingChosen` | App: `DASHURI_USER_CHOICE_BILLING=false`. Server: `PLAY_ALT_BILLING_ENABLED=false` | Off |
| Website `dashuri.in/app/buy` | `Buy.tsx` → `POST /v1/purchases/orders` (channel `web`) | Server: `RAZORPAY_WEB_CHECKOUT_ENABLED`. Page: shows Pay only when `direct_checkout` is present | Off once production sets the flag to `false` (see §3) |
| Razorpay verify / webhook / poll / reconcile / staff refund | `/v1/purchases/orders/{id}/verify`, `/v1/webhooks/razorpay`, `poll-razorpay-orders`, reconciliation, admin refunds | Server: `RAZORPAY_ENABLED` | **Stays on**, for orders created before the switch |
| Cashfree | `/v1/purchases/cashfree/*` | Server: `CASHFREE_ENABLED=false` | Off (legacy) |

- There is **no Firebase Remote Config**. App switches are compile-time `--dart-define` values.
- Every switch is enforced again by the server. A modified client cannot get around it.
- Diamonds are credited **only** by the server:
  - on a Google Play purchase the server has verified, or
  - on a Razorpay payment captured at the exact amount.
- Each credit is a ledger entry with a unique idempotency key, either `purchase_token_hash` or `purchase_credit:razorpay:<order>`.

## 2. Google Play Billing checks (verified in code and tests)

- The product ID and package name are checked server-side, through the Android Publisher `purchases.products.get` call on the configured `PLAY_PACKAGE_NAME`.
- The token must belong to the buyer: `obfuscatedExternalAccountId` must equal `sha256(user id)`.
- The token is stored only as a SHA-256 hash.
  - Reuse by the same user returns the same credit.
  - Reuse by another account is refused.
  - Concurrent submissions credit once.
- **Purchase states:**
  - **purchased:** credited once, then consumed. A failed consume is retried on replay.
  - **pending:** recorded as pending and credited later by RTDN.
  - **cancelled:** rejected, no credit.
  - **licence tester:** refused and consumed, no credit.
  - **unknown token:** `purchase_token_invalid`.
- **Recovery:** the app re-reports every purchase the store re-delivers (`purchase_recovery_test.dart`). The server handles a replay idempotently.
- **Refunds and voids:** RTDN plus the voided-purchases poll reverse only unspent Diamonds, and reservations from a live call are kept. A retired pack is still credited for a purchase the server already knew.
- Ledger postings are append-only, and every entry balances (tests check `ledgerBalanced`).

## 3. The switch (no new configuration system)

**Play-only mode (the target for production):**

```
RAZORPAY_ENABLED=true                 # keep: verify, webhook, poll, reconcile, refunds of earlier orders
RAZORPAY_WEB_CHECKOUT_ENABLED=false   # no new Razorpay order from any client
PLAY_ALT_BILLING_ENABLED=false        # no Razorpay through user choice billing
DASHURI_USER_CHOICE_BILLING=false     # app build define (config/production.json)
```

- Do **not** use `RAZORPAY_ENABLED=false` to disable Razorpay.
  - It would also stop the webhook, the poll job, reconciliation and staff refunds (`rail_disabled`).
  - A customer who paid just before the switch would then not be credited automatically.
- Razorpay keys, the webhook secret, code, tables and history are all kept.

**What is enforced:**
- `CreateGatewayOrder` refuses channel `web` (and an empty channel) with `alternative_billing_required`. It refuses `play_user_choice` with `alt_billing_disabled`. No row is written.
- `GET /v1/purchases/packages` omits `direct_checkout`, so the website and app +31 hide Razorpay.

**Production change (needs approval; not applied):**

```
gcloud run services update dashuri-api --region asia-south1 --project dashuri-prod \
  --update-env-vars RAZORPAY_WEB_CHECKOUT_ENABLED=false
```

- **Rollback:** the same command with `=true`, or move traffic back to the previous revision.
- No migration is involved.
- The currently deployed code already enforces this flag. The code changes below only improve wording and tests.

## 4. Reactivation (future, separate approval)

**Website checkout:** set `RAZORPAY_WEB_CHECKOUT_ENABLED=true`, and restore the website purchase wording.

**In-app Razorpay through Google's choice screen** needs all of the following:
1. An organisation account with D-U-N-S, and enrolment in user choice billing.
2. `PLAY_ALT_BILLING_ENABLED=true`, with `PLAY_ALT_BILLING_TAX_BPS` confirmed by the CA.
3. An app built with `DASHURI_USER_CHOICE_BILLING=true`.
4. Play Console declarations.

## 5. Tests

- **Go integration** (`money_play_only_integration_test.go`):
  - In Play-only mode, every new Razorpay order is refused, whatever channel or token the client sends, and nothing is stored.
  - A Play purchase still credits exactly once and is consumed.
  - An order paid before the switch is credited by its late webhook exactly once.
  - History stays readable, reconciliation shows no ledger mismatch, and a staff refund still works.
  - Cancelled and unknown Play tokens never credit.
- **Existing suites** still pass: Play (concurrency, replay, pending→RTDN, voided, tester, retired pack), Razorpay, web checkout and user choice.
- **Flutter** (`purchase_bloc_test.dart`): a failed or cancelled Play purchase never creates a Razorpay order or checkout (no fallback). Direct Razorpay is refused when the server switch is off.
- **Website** (`checkout.test.tsx`): with checkout off, no Pay buttons appear and the page says website payments are paused.
