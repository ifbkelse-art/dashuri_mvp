# Dashuri website on Netlify (`dashuri.in`): deployment readiness

Date: 10 Dec 2026. Audit only. Nothing was deployed, and no DNS, Firebase, Razorpay, GCP or database setting was changed. Main is at `ee0f857` (CI run 48514587455 green).

Status key: **READY**, **NEEDS CONFIGURATION**, **BLOCKED**, **REQUIRES MANUAL VERIFICATION**.

## Summary

The website build itself is ready: a clean production build passes, and the bundle contains no demo checkout, PayU code, development hosts, secrets or source maps. A deploy that includes the web app (`/app/`, sign-in and Razorpay checkout) is **not ready**. These must be done first:

1. **Firebase:** `dashuri.in` is not an authorized domain, and production Firebase has no web app for the customer site. Without that app, the web build has no Firebase config, falls back to Supabase SMS, and production Supabase has no real SMS provider. Customers could not sign in.
2. **CSP (code change):** the `/app/*` security policy does not allow Firebase phone sign-in (reCAPTCHA and Google identity endpoints). Even with Firebase configured, sign-in would be blocked by the browser.
3. **Local production settings:** `apps/web/.env.production.local` points at the **dev** API and the **dev** Supabase project. A build run from it would ship a site talking to dev.
4. **Website content (code change):** the pricing page lists the **old** packs (₹99 to ₹5,999), not the 8 Economy V2 packs. Several pages and policies say Diamonds are bought only through Google Play, and the privacy policy does not name Razorpay.
5. **Razorpay:** the dashboard's registered website must include `dashuri.in` before live checkout on it.

The static site alone, which is what is live today, can stay as it is. Its only gap is the canonical URL, which still says `dashuri.netlify.app`.

## 1. Current deployment architecture — READY (understood)

| Part | What it is | Where it runs |
|---|---|---|
| `apps/website` | Static marketing and policy site (19 pages, no JS), built by `build.mjs`, checked by `check.mjs` | Netlify project **dashuri** (`dashuri.netlify.app`), now also `dashuri.in` |
| `apps/web` | Customer web app (React/Vite), served at `/app/` | Built into the same `dist/` by `apps/website/build-with-app.mjs`; **not deployed yet** (`/app/` returns 404 today) |
| API | Go on Cloud Run, `dashuri-prod`, revision `00036-laf` | `https://dashuri-api-72063431127.asia-south1.run.app`. The web app reaches it via the Netlify proxy `/api/*` (same origin, no CORS). |
| Admin console | Separate Firebase Hosting app | `https://dashuri-admin.web.app` (only origin in `ADMIN_ORIGINS`) |

The **production deployment target** is the existing Netlify project `dashuri`, deploying the combined `apps/website/dist` (site plus `/app/`).

## 2. Netlify project / repository configuration — REQUIRES MANUAL VERIFICATION

- `apps/website/netlify.toml` sets the build command `node build.mjs && node check.mjs --production` (**static site only**), publish dir `dist`, and Node 20. The base directory must be `apps/website`.
- The README describes **drag-and-drop** deploys of `apps/website/dist` built locally with `build-with-app.mjs`.
- **To verify (founder):** in Netlify → dashuri → Project configuration → Build & deploy, check whether the project is linked to the GitHub repo.
  - **If linked:** every push to `main` auto-deploys, using the static-only command, so the web app would never be included. Either switch to drag-and-drop deploys, or change `netlify.toml` to build with the app (code change, approval) and add the environment variables from section 4 in Netlify.
  - **If not linked (drag-and-drop):** deploys happen only when someone uploads `dist`. That matches the README, and this audit recommends it for the first launch.
- The Netlify connector in this session is signed in to a different Netlify account, so the dashuri project's settings could not be read here.

## 3. Build command and publish directory — READY

- **Website plus app (production):** `cd apps/website && node build-with-app.mjs`, then publish `apps/website/dist`.
- The package manager is npm; `apps/web/package-lock.json` is tracked, and the website has no dependencies.
- **Clean local build, 10 Dec** (dist folders deleted first, production public values passed as environment variables, no file changed): **PASS**.
  - 19 pages checked with `--production`.
  - Vite: 153 modules, built in 473 ms.
  - `_redirects`: `/api/* → https://dashuri-api-72063431127.asia-south1.run.app/:splat 200` and `/app/* → /app/index.html 200` (SPA routing).
- **Bundle scan:**
  - Absent: `payu`, demo checkout (`settleDemoOrder`, `DemoAuth`, `DEMO_PACKS`), dev Supabase ref or dev project number, `rzp_live`/`rzp_test`, key or webhook secrets, `sourceMappingURL` (no `.map` files; `build.sourcemap: false`), `localhost`.
  - Present and expected: the production Supabase URL and publishable key (both public), `checkout.razorpay.com`, `/v1/purchases/orders`.
  - Three `console.log` calls come from libraries, not Dashuri code.
- Vite warns that the main JS chunk is about 500 KB (Firebase SDK). It is a performance note, not a blocker.

## 4. Environment variables (build time only; all public, no secrets)

`VITE_*` values are compiled into the browser bundle. **No secret may be placed in them.** The Razorpay key secret, webhook secret and Supabase secret key live only on Cloud Run (Secret Manager).

| Variable | Value / source | Status |
|---|---|---|
| `VITE_API_BASE_URL` | `/api` | READY |
| `API_PROXY_TARGET` | `https://dashuri-api-72063431127.asia-south1.run.app` (prod Cloud Run) | READY |
| `VITE_SUPABASE_URL` | `https://qrexseposyzqzjpyxslv.supabase.co` (prod; confirmed via the Supabase connector) | READY |
| `VITE_SUPABASE_PUBLISHABLE_KEY` | prod publishable key `sb_publishable_…` (public; confirmed via the connector) | READY |
| `VITE_FIREBASE_API_KEY` | Browser API key of the prod web app "Dashuri Web" (key id `d754ab56…`, created 10 Dec). Restrict it to HTTP referrers `https://dashuri.in/*`. | READY (value exists); key restriction NEEDS CONFIGURATION |
| `VITE_FIREBASE_AUTH_DOMAIN` | `dashuri-prod.firebaseapp.com` | READY |
| `VITE_FIREBASE_PROJECT_ID` | `dashuri-prod` | READY |
| `VITE_FIREBASE_APP_ID` | `1:72063431127:web:13b0ce8981b4a2246d5b92` ("Dashuri Web") | READY |
| `NODE_VERSION` | `20` (already in `netlify.toml`) | READY |

**BLOCKED: local file.** `apps/web/.env.production.local` (git-ignored) currently holds the **dev** API (`…725481537590…`) and the **dev** Supabase ref. It must be replaced with the production values above before any local production build. It contains only public values; with approval, Claude can update it.

## 5. Domain and DNS — READY (website), decisions pending (api/admin)

Verified read-only on 10 Dec via 1.1.1.1, 8.8.8.8 and Hostinger's own nameservers:

| Name | Record | Status |
|---|---|---|
| `dashuri.in` | A `75.2.60.5` (Netlify) | READY |
| `www.dashuri.in` | CNAME `dashuri.netlify.app`; Netlify 301 → `https://dashuri.in/` | READY |
| `help.dashuri.in` | CNAME `dashuri.netlify.app`; serves the home page | NEEDS CONFIGURATION: the `/contact/` redirect is a code change |
| Mail records (SPF `-all`, null MX, DMARC reject) | unchanged | READY |
| `api.dashuri.in` | not created | NOT NEEDED for the website (it uses `/api`). Optional later: Cloud Run domain mapping is unsupported in asia-south1, so it would need a Firebase Hosting rewrite (plan §4). |
| `admin.dashuri.in` | not created | Decision. Recommendation: keep `dashuri-admin.web.app`. Publishing needs a Firebase custom domain, `ADMIN_ORIGINS` and authorized domains. |
| Nameservers | Hostinger `dns-parking.com` | READY (no change needed) |
| TTLs | 50–300 s | NEEDS CONFIGURATION: raise to 3600 once stable |

## 6. HTTPS — READY

- A Let's Encrypt certificate covers `dashuri.in`, `www.dashuri.in` and `help.dashuri.in`. It was issued 10 Dec, is valid until 10 Mar 2027, and Netlify auto-renews it.
- `http://` returns 301 to `https://`, and HSTS is set (`max-age=31536000`).
- `includeSubDomains`/preload are not set, which is right for now.

## 7. Firebase phone authentication (`dashuri-prod`)

Read-only check through the Identity Toolkit and Firebase Management APIs:

| Item | Finding | Status |
|---|---|---|
| Phone provider | Enabled | READY |
| SMS regions | Allowlist: India only | READY |
| Blocking function | Present (SMS limit) | READY |
| Authorized domains | `localhost`, `dashuri-prod.firebaseapp.com`, `dashuri-prod.web.app`, `dashuri-admin.web.app`, `dashuri-admin.firebaseapp.com`. **`dashuri.in` is missing.** | **NEEDS CONFIGURATION** (manual, Firebase Console) |
| Web apps | "Dashuri Admin" and **"Dashuri Web"** (`…:web:13b0ce…`, ACTIVE; registered by the founder 10 Dec, confirmed via API) | READY |
| Browser API key restrictions | Could not be read (permission denied) | REQUIRES MANUAL VERIFICATION: the key must allow referrer `https://dashuri.in/*` and the Identity Toolkit / Token Service APIs |
| reCAPTCHA | The web uses Firebase's invisible reCAPTCHA (`RecaptchaVerifier`). No reCAPTCHA Enterprise config is set, so the default v2 flow applies. | READY, but the **CSP blocks it** (section 10) |
| Flow | Browser → `POST /api/v1/auth/phone/allowance` (daily SMS limit) → Firebase sends SMS → code confirmed → Firebase ID token → `POST /api/v1/auth/phone/session` → Supabase session. **No redirect or callback URL is used.** | READY (code) |
| Supabase fallback | Without `VITE_FIREBASE_*` the web uses Supabase SMS. Prod Supabase has only a placeholder SMS provider, so **sign-in would fail**. | BLOCKED until the Firebase web config exists |

**Manual steps (Firebase Console, project dashuri-prod):**
1. Project settings → Your apps → Add app → Web, named "Dashuri Web" (no Hosting). Note the API key and App ID; both are public.
2. Authentication → Settings → Authorized domains → add `dashuri.in` (and `www.dashuri.in` only if it will ever serve the app; it redirects today).
3. Google Cloud Console → APIs & Services → Credentials → the web app's browser key → Application restrictions: HTTP referrers `https://dashuri.in/*`.

## 8. Razorpay website checkout

| Item | Finding | Status |
|---|---|---|
| Public key | Delivered per order by the API (`key_id`). The bundle has no key or secret. | READY |
| Production flags | `RAZORPAY_ENABLED=true`, `RAZORPAY_WEB_CHECKOUT_ENABLED=true` on `00036-laf`. Key secret and webhook secret come from Secret Manager. | READY |
| Endpoints | `POST /v1/purchases/orders`, `/verify`, `GET /orders/{id}`, `/history`, plus the webhook `POST /v1/webhooks/razorpay`. All exist in prod, and the website calls them through `/api`. | READY |
| Lifecycle | Success, cancel, pending, failure and refresh are handled server-side (see `docs/engineering/RAZORPAY_WEBSITE_CHECKOUT_IMPLEMENTATION.md`). CI is green. | READY (code) |
| CSP | `/app/*` allows `checkout.razorpay.com`, `api.razorpay.com` and `lumberjack.razorpay.com` | READY (confirm in the first browser test) |
| Webhook | Already configured for the prod API (proven 9 Dec with a ₹1 payment) | REQUIRES MANUAL VERIFICATION: confirm the events (`payment.captured`, `payment.failed`, `refund.*`, disputes) are still enabled |
| Website registration | Razorpay live accounts may refuse payments from an unregistered website | **NEEDS CONFIGURATION**: add `https://dashuri.in` in Razorpay Dashboard → Account & Settings → Website and app details |
| Website policies | The Refunds, Terms, Privacy and FAQ pages describe Google Play only. The privacy policy does not name Razorpay as payment processor. | **BLOCKED for live website checkout**: content change, founder's decision |
| Pricing page | Shows the old packs (₹99–₹5,999); the API sells the 8 Economy V2 packs (₹19–₹4,999) | **BLOCKED**: code change |
| Test mode vs live | Prod refuses test keys, so the **production site can only take live payments**. A test-mode run needs a separate preview build pointing at the **dev** API (Razorpay test keys), with its own Firebase authorized domain in `dashuri-dev`. | Test mode: NEEDS CONFIGURATION. Live: after the items above. |

## 9. Production API integration — READY, with one note

- The website calls the API only through `https://dashuri.in/api/*` (Netlify proxy), with no CORS. The API's CORS allows only the admin origin, which is correct.
- Every customer endpoint requires the Supabase bearer token, and the API checks ownership server-side.
- **Note (P2):** the API's per-IP limit on OTP requests (`phoneauth`: burst 30, then 1 per 20 s) reads the last `X-Forwarded-For` entry. Behind the Netlify proxy, that is Netlify's address, so **all website users would share a few Netlify IPs' allowance**. That is harmless at launch volumes, but a busy hour could throttle web sign-ins. The fix is a backend change: trust Netlify's client-IP header only for requests that carry a shared secret header set by the proxy. It needs a decision.

## 10. Security checks

| Check | Result | Status |
|---|---|---|
| HTTPS, HSTS, nosniff, frame DENY, Referrer-Policy | Live on `dashuri.in` | READY |
| Static-page CSP | `default-src 'none'`, no scripts | READY |
| `/app/*` CSP vs Firebase | **Missing** what Firebase phone sign-in needs: `script-src https://www.google.com https://www.gstatic.com`; `frame-src https://www.google.com https://dashuri-prod.firebaseapp.com`; `connect-src https://identitytoolkit.googleapis.com https://securetoken.googleapis.com https://www.google.com`. Sign-in would be blocked. | **BLOCKED**: code change in `apps/website/src/headers.mjs` / `build-with-app.mjs` |
| Build guard for Firebase | `build-with-app.mjs` does not require the `VITE_FIREBASE_*` values, so a production build can silently ship the broken Supabase-SMS fallback | NEEDS CONFIGURATION: code change (fail the build without them) |
| Secrets in bundle | None | READY |
| Source maps / debug | None / off | READY |
| Admin exposure | No `/v1/admin` calls in the website bundle; the admin console is a separate app | READY |
| Redirects | SPA fallback is limited to `/app/*`; the `/api/*` proxy goes to the prod API only | READY |
| Stale PayU files | `apps/website/PAYU_CHANGES.md` and `payu-review-changes.patch` are still tracked (not deployed) | P3: remove in a cleanup commit |
| Canonical URL | `src/site.mjs` `origin` is `https://dashuri.netlify.app` | NEEDS CONFIGURATION: change to `https://dashuri.in` (code change) |

## 11. Pre-deployment checklist

- [ ] Founder: Firebase "Dashuri Web" app, authorized domain `dashuri.in`, browser-key referrer restriction (section 7).
- [ ] Founder: Razorpay registered website `https://dashuri.in`; confirm the webhook events.
- [ ] Founder: confirm how the Netlify project deploys (Git-linked or drag-and-drop).
- [ ] Founder decision: website purchase wording in Terms, Refunds and Privacy (Razorpay as processor; no-refund policy as decided).
- [ ] Code (approval): Firebase CSP plus the build guard; canonical origin `dashuri.in`; Economy V2 pricing table; website-purchase wording; `help` → `/contact/` redirect; optionally the `netlify.toml` app build.
- [ ] Update `apps/web/.env.production.local` to the production values (approval).
- [ ] Optional preview first: a test-mode build against the dev API on a Netlify draft URL, to try sign-in and checkout without real money.
- [ ] Re-run the full validation suite and a clean production build, and re-scan the bundle.

## 12. Deployment procedure (after approvals)

1. `cd apps/website && node build-with-app.mjs`, using the production values from section 4.
2. Check that `dist/_redirects` points `/api` to the prod run.app URL, that `dist/_headers` has the Firebase and Razorpay CSP, and that the bundle scan is clean.
3. Netlify → dashuri → Deploys → drag `apps/website/dist`, or let the linked build run if the Git route is chosen.
4. Keep the previous deploy available for instant rollback.

## 13. Post-deployment smoke tests

1. `https://dashuri.in` returns 200 with a valid certificate; `www` returns 301; `http` returns 301 to https.
2. `https://dashuri.in/app/` loads, with no CSP errors in the browser console.
3. Sign in with a real phone number: the SMS arrives, the code works, and the session persists across a refresh.
4. Buy page: the 8 packs show the correct prices; open Razorpay Checkout and close it; the result page shows "window was closed" and no credit.
5. With approval: one ₹19 or ₹1 test-pack live payment. Check the credit in the web wallet and the Android app, and the purchase history.
6. `https://dashuri.in/api/readyz` returns 200 through the proxy.

## 14. Rollback

- **Website:** Netlify → Deploys → previous deploy → "Publish deploy" (instant).
- **Domain:** the `*.netlify.app` address keeps working. To fully revert DNS, set the A record back to `2.57.91.91` and the `www` CNAME back to `dashuri.in` in Hostinger.
- **Payments:** live orders keep being credited by the webhook and poll even if the site is rolled back. Disabling web checkout (`RAZORPAY_WEB_CHECKOUT_ENABLED=false`) is a production change, for emergencies only, with approval.

## 15. Outstanding blockers and owners

| # | Blocker | Owner | Status |
|---|---|---|---|
| B1 | Firebase: ~~customer web app~~ (done 10 Dec); authorized domain `dashuri.in` and browser-key restriction still to do | Founder (Console) | NEEDS CONFIGURATION |
| B2 | `/app/*` CSP did not allow Firebase phone sign-in; build did not require the Firebase config | Claude | FIXED 10 Dec, uncommitted. reCAPTCHA renders and verifies under the new CSP in a browser test with the prod key (the old CSP blocks it: control run). |
| B3 | `.env.production.local` pointed to dev | Claude | FIXED 10 Dec: prod API, prod Supabase and the 4 prod Firebase values (dev copy backed up outside the repo) |
| B4 | Pricing page showed the old packs | Claude | FIXED 10 Dec, uncommitted: 8 Economy V2 packs, direct and Google Play Diamonds |
| B5 | Terms, Refunds, Privacy and FAQ said Google Play only; Razorpay not named | Founder approved the wording 10 Dec | FIXED 10 Dec, uncommitted: policy version 1.3 (effective date to be set to the go-live day), Razorpay and Firebase named as processors, refund-on-request terms, home/FAQ/pricing notes |
| B6 | Razorpay registered website `dashuri.in` | Founder (Dashboard) | NEEDS CONFIGURATION |
| B7 | Netlify deploy method (Git-linked or drag-and-drop) | Founder | REQUIRES MANUAL VERIFICATION |
| B8 | Canonical origin and `help` redirect | Claude | FIXED 10 Dec, uncommitted: origin `https://dashuri.in`, `help.dashuri.in/*` → `/contact/` (301), plus `sitemap.xml` and `robots.txt` (`/app/` not indexed) |
| B9 | Per-IP OTP limit behind the Netlify proxy | Decision (backend change) | P2, not blocking launch |
| B10 | Raise DNS TTLs to 3600 | Founder (Hostinger) | After 1–2 stable days |

## 16. Deployment artifact verification (10 Dec 2026, commit `58ed06a`)

The artifact was built from a clean tree (website and web app sources identical to `58ed06a` and `origin/main`; CI run 48519555607 green). It has **not** been uploaded.

- **Build:** `cd apps/website && node build-with-app.mjs` → exit 0.
  - Site: 19 pages built, and `check.mjs --production` passes.
  - App: `tsc` OK; Vite 153 modules. One warning: the main JS chunk is 508 KB (136 KB gzip, Firebase SDK). This affects performance only.
- **Artifact:** `apps/website/dist`, 728 KB, 30 files.
  - 19 site pages plus `404.html`, `styles.css`, `favicon.svg`, `robots.txt`, `sitemap.xml` (18 URLs), `_headers`, `_redirects`.
  - The app: `app/index.html`, `app/manifest.webmanifest`, and `app/assets/` (2 JS files, 1 CSS file).
  - No source maps, dotfiles, `.env`, `.md`, `.patch`, `.log` or TypeScript files.
- **Links:** 629 local `href`/`src` references checked, 0 broken.
- **Pricing:** the 8 rows on `/pricing/` match production `economy.diamond_packages` (active rows, read-only query) exactly: price, direct Diamonds and Google Play Diamonds.
- **Policy:** Terms, Refunds and Privacy show "Version 1.3 · Effective 10 December 2026". **The date must equal the go-live day.** If the upload is not on 10 Dec 2026, change `effectiveDate` in `apps/website/src/site.mjs` first (founder's approval) and rebuild.
- **Baked config (bundle):**
  - `VITE_API_BASE_URL=/api`, with `_redirects` proxying to the prod run.app URL.
  - Production Supabase URL and publishable key.
  - Firebase: project `dashuri-prod`, auth domain `dashuri-prod.firebaseapp.com`, App ID `…:web:13b0ce…`, browser key (public).
  - Not baked: Razorpay key (it comes from the API per order), `API_PROXY_TARGET` or `DEV_API_TARGET`.
- **Absent from the bundle:** PayU, demo checkout, dev Supabase/project/API hosts, `rzp_live_`/`rzp_test_` strings, secrets, `sourceMappingURL`. Two `localhost` strings are library defaults (supabase-js, Firebase popup), not configuration.
- **Production API (read-only):**
  - Revision `00036-laf` at 100%; `readyz` 200 directly and through the local proxy emulation.
  - `RAZORPAY_ENABLED=true`, `RAZORPAY_WEB_CHECKOUT_ENABLED=true`, `PLAY_ALT_BILLING_ENABLED=false`, `FIREBASE_PROJECT_ID=dashuri-prod`.
  - Razorpay key secret and webhook secret come from Secret Manager.
  - `RAZORPAY_KEY_ID` equals the dashboard's live key.
- **Firebase:**
  - `dashuri.in` is an authorized domain.
  - The browser key is restricted: a request with Referer `https://dashuri.in/` is allowed; another site is denied.
- **Local smoke test:** `dist` served by a Netlify-like server (same `_headers` CSP, `/app/*` fallback, `/api` proxy, GET only).
  - `/`, `/pricing/`, `/terms/`, `/app/`, `/app/buy` and deep `/app/…` all return 200.
  - `/app/buy` shows the sign-in page, with no CSP errors.
  - No code was sent and no order was created.
- **P3 (pre-existing, not blocking):** `/app/assets/*` also matches `/app/*`. Netlify then sends both `Cache-Control` values, so long caching of hashed assets may not apply. This is performance only.
- **Note:** `OTP_UNLIMITED_NUMBERS` on prod holds one reviewer number (Play review). It bypasses the API's daily SMS limit only; Firebase still sends real SMS to it.

## 17. Dev webhook on the live Razorpay account: inspection (10 Dec 2026, read-only)

These facts come from Cloud Run request logs (dashuri-dev, last 40 days) and read-only queries of `finance.webhook_events` in the dev and prod databases.

- **Dev requests:** the dev API (`dashuri-api-n5foxjcqja-el.a.run.app`, test keys `rzp_test_`) received 17 webhook requests: 1 Dec (3 × 200, 1 × 401), 9 Dec (6 × 200) and 10 Dec (7 × 200).
- **Dev test payments:** 2 orders (1 Dec ₹99, 9 Dec ₹1) exist only in dev and were applied there. These came through the Test Mode webhook, as `docs/payments/RAZORPAY.md` describes.
- **Live payments reaching dev:** 3 orders (10 Dec: one ₹1, two ₹19) exist in **prod**, and their events were *also* delivered to dev. Dev accepted the signatures (HTTP 200), stored the events, and marked them `ignored`, since there is no matching order in dev, so dev credited nothing. One live `payment.failed` event (₹19) was stored the same way.
  - **Consequence:** live payment event payloads, which can include the payer's email and phone, are being copied into the dev database. They have no effect on money.
- **Dependencies:** nothing depends on the live-mode dev webhook.
  - Dev testing uses Test Mode payments, which Razorpay sends only to Test Mode webhooks.
  - The repo's references to the dev URL are the scheduler and Firebase functions, not Razorpay.
- **Recommendation (founder's decision, production change):** disable, don't delete, the live-mode webhook for the dev URL.
  - First confirm in Razorpay with **Test Mode on → Webhooks** that a test-mode dev webhook exists, so dev testing keeps working.
  - Leave the prod webhook untouched.
  - Optionally, later, delete the 4 copied live events' payloads from the dev database (a separate approval).

**Update, 10 Dec 2026:** Razorpay verified `https://dashuri.in` ("Your website has been successfully verified"). `dashuri.netlify.app` stays approved. No new key is needed: the live key `rzp_live_UA2YMveAA8EYcP` (generated 9 Dec) works for all approved sites and is already in production. Still open: the founder's optional ₹19 live payment on dashuri.in, then removing reviewer number …00101.
