# Dashuri web app

The customer app in a browser (React + Vite + TypeScript), served at `/app/` on the same site as the policy pages. It is a **second frontend on the same backend**: the same Go API, the same phone sign-in and account, and the same wallet and ledger as the Android app. It adds no endpoints and holds no business logic of its own. Diamonds bought here are in the Android app at once, and the reverse.

## What it covers
Sign-in by phone code (Firebase phone auth when the `VITE_FIREBASE_*` settings are present, otherwise Supabase's own SMS) → age gate → profile → community rules (the same order as the Android app) → Discover (search, Verified filter, host profile) → Messages (threads, send) → Wallet (balances, ledger, purchase history) → Buy Diamonds (Razorpay website checkout, below) → Profile (edit, privacy and consents, blocked people, data copy, account deletion, every policy). Report and block are on host profiles.

## Not in the web app (yet)
Video calls (the call button is disabled and says so), host mode and onboarding, ID verification screens, photo upload, push notifications, reels and gifts. Say this plainly to anyone reviewing it.

## Buy Diamonds: Razorpay website checkout
The full design, lifecycle and test list are in `docs/engineering/RAZORPAY_WEBSITE_CHECKOUT_IMPLEMENTATION.md`.

- **The server decides everything.** `GET /v1/purchases/packages` lists the packs. The website shows each pack's `direct_diamonds` (Economy V2 direct rate) and its ₹ price. The Pay buttons appear only when `rails` includes `razorpay` **and** `direct_checkout` is present; the API sends that only while `RAZORPAY_WEB_CHECKOUT_ENABLED=true` on the server.
- **Flow:**
  1. `POST /v1/purchases/orders` `{product_id, channel:"web"}`, with an `Idempotency-Key` per attempt. The key is kept for a retry after a network or server failure, and replaced after a definitive refusal.
  2. Razorpay Checkout (`checkout.js`, loaded from Razorpay with a 15 s timeout) opens with the order's **public** `key_id` and `provider_order_id`.
  3. The success response goes to `POST /v1/purchases/orders/{id}/verify`.
  4. `/buy/result` shows what `GET /v1/purchases/orders/{id}` says.
- **Nothing in the browser can credit Diamonds.** The server verifies the signature, then that the payment is captured with the exact amount and currency, then credits the ledger exactly once. The Razorpay webhook and the server's 10-minute poll credit payments the browser never reported (window closed, UPI finished later, lost connection).
- **Card, UPI and bank details** are typed only into Razorpay's frame. The web app never sees them and logs nothing about payments. `localStorage` holds only the last Dashuri order id, so a refresh can find it again.
- **CSP:** `apps/website/src/headers.mjs` allows Razorpay on `/app/*` only: `script-src checkout.razorpay.com`, `frame-src api.razorpay.com checkout.razorpay.com`, `connect-src api.razorpay.com lumberjack.razorpay.com`.
- **The Android app does not link here** (Google Play policy). Do not add links or purchase calls-to-action to the website from the app.

## Settings (all public, build-time)
`VITE_*` values are bundled into the browser, so **never put a secret in them**. The Razorpay key id comes from the API per order, and the key secret and webhook secret exist only on the server (Secret Manager).

| Setting | Meaning |
|---|---|
| `VITE_API_BASE_URL` | `/api` (Netlify proxies it to the API; no CORS needed) |
| `API_PROXY_TARGET` | The API's https URL; build-time only, written into the Netlify proxy rule |
| `VITE_SUPABASE_URL`, `VITE_SUPABASE_PUBLISHABLE_KEY` | Supabase project URL and publishable (public) key |
| `VITE_FIREBASE_API_KEY`, `VITE_FIREBASE_AUTH_DOMAIN`, `VITE_FIREBASE_PROJECT_ID`, `VITE_FIREBASE_APP_ID` | Optional. Firebase web config for phone sign-in (public by design). The site's domain must be a Firebase authorized domain. |

## Run locally
```sh
cd apps/web && npm install
# .env.local (git-ignored): VITE_API_BASE_URL=/api, VITE_SUPABASE_URL, VITE_SUPABASE_PUBLISHABLE_KEY, DEV_API_TARGET=<API url>
npm run dev     # http://localhost:5175/app/  (the dev server proxies /api to DEV_API_TARGET)
npm test && npm run typecheck
```
Point `DEV_API_TARGET` at a **test-mode** API (Razorpay test keys) for checkout work. Against production, a payment is a real payment.

## Demo build
`node apps/website/build-with-app.mjs --demo` (or `npm run dev:demo`) builds a frontend-only demo with sample data in the browser. No real key or URL is bundled. Every screen shows a DEMO banner, and sign-in takes any 10-digit number with code `123456`. **The demo takes no payments:** it offers no payment rail, creates no orders and never simulates a credit.

## Ship it with the website
`apps/website/build-with-app.mjs` builds the static site and this app into one `dist/`. Put the settings in `apps/web/.env.production.local` (git-ignored). The build refuses to run without them, so a "Not configured" page cannot ship. Check `dist/_headers` for the Razorpay CSP, then drag `apps/website/dist` onto the Netlify Deploys page (only with approval).
