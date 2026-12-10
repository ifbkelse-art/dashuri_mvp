# Dashuri: the complete overview (from scratch to 10 Dec 2026)

**Written 10 December 2026.**
- **Repository:** `github.com/ifbkelse-art/dashuri_mvp`, branch `main` at `4ec1da5`, 149 commits.
- **Company:** BK ENTERPRISES, sole proprietorship. The founder is Balakumaaran Bharathiyar.
- **Sources:** this file is built from the code, the git history, the release docs and the project notes. Where it disagrees with the code, trust the code.

---

## 1. What Dashuri is

Dashuri is a **paid one-to-one video-call app for adults (18+) in India**, Android first.

- **Customers** buy **Diamonds**. They spend them on video calls with hosts (billed per second) and on virtual gifts.
- **Hosts** earn **Beans** from every call and gift, and withdraw them as rupees to UPI or a bank account.
- Around the calls: **chat** (with push notifications), **Reels** (short host videos), **saved hosts** with online alerts, a **Verified Host** badge, and safety tools (report, block, moderation, strikes).
- **Staff** run everything from a separate **admin console**: verification, moderation, reports, finance, refunds and payouts.

### The money in one table (Economy V2, live since 10 Dec)

| Rule | Value |
|---|---|
| Diamonds per ₹1 (Razorpay / web, "direct") | **63**, plus a pack bonus of 0–15% |
| Diamonds through Google Play | **85%** of the direct amount (Google's fee is covered by giving fewer Diamonds) |
| Packs | ₹19 → 1,200 direct / 1,020 Play · ₹49 · ₹99 · ₹249 · ₹499 · ₹999 · ₹2,499 · ₹4,999 (8 packs) |
| Host earning | **0.6 Beans per Diamond** (5 Diamonds → 3 Beans) |
| Beans to rupees | **200 Beans = ₹1** |
| Call price by host level | L1 600 · L2 900 · L3 1,200 · L4 1,800 · L5+ 2,400 Diamonds per minute (hosts no longer choose) |
| Billing | Per second, only while both people are connected |
| Gifts | 10 to 30,000 Diamonds; all amounts are multiples of 5 |
| Bean hold | 7 days on hold, then available |
| Withdrawal | Verified hosts only; 5% processing fee; no TDS/PAN deduction (founder's decision) |
| Refunds | None automatic. A customer may ask with proof; staff decide. Hosts are never charged back; Dashuri takes the loss (decided 10 Dec) |

Earlier rules, now retired:
- the original 16,670 Diamonds → 10,000 Beans rule;
- hosts setting their own price, up to a level cap;
- the **Free Call Card** (removed 3 Dec);
- the 5:4 model (modelled only, never shipped).

---

## 2. Timeline

| Date (2026) | Milestone |
|---|---|
| Up to 17 Nov | Business-model discovery (report v0.3), six-month financial simulation, database design |
| 21 Nov | Clean repo `dashuri_mvp` created from the original project. Go backend foundation (JWT/JWKS auth, Postgres, ledger, realtime) and Flutter foundation (design system, routes) built, then every feature module |
| 22 Nov | MVP complete; security review fixes; first hosted backend (Supabase + Cloud Run); first APK on the founder's phones; Stream video fixed at 720p; app icon; in-call chat and Reels experiments |
| 23 Nov | Whole-app UI/UX and accessibility pass; Dark Mode with a contrast auditor; call reliability fixes; Verified Host and level pricing |
| 24 Nov | Google Play Billing end to end (internal track); Play refund handling; admin console built; 5:4 monetization modelled |
| 25 Nov | Public website and v1.0 policies on Netlify |
| 26–27 Nov | Host Home online session, virtual gifts, waiting room, arrival selfie, Reels moved to Cloudflare R2 with our own ffmpeg pipeline |
| 28–29 Nov | Closed-test build v4; React web app (`apps/web`) and a PayU rail prototype |
| 30 Nov | Payments "Approach B": Razorpay integrated (Cashfree had rejected the category); Play user-choice billing groundwork |
| 1 Dec | Production environment created: GCP `dashuri-prod` and Supabase prod. Firebase phone OTP (3 SMS per number per day). Scheduled-job tick. Chat push |
| 2 Dec | Moderation system (chat filter, AI photo/video checks, 5-strike suspension); manual UPI payouts; closed-testing build 13 |
| 3 Dec | Nightly DB backups and email alerts; GitHub Actions CI; Free Call removed; background call hold (45 s); SMS hook built |
| 5–6 Dec | Play install error 1010 traced to stale Play Store data on the test phones |
| 7 Dec | Admin console live; gifts, in-call chat and arrival photos switched on; Reels launched on R2; open hosting with a Verified badge and a 5-call limit; official guide account and 9 guide videos |
| 8 Dec | SMS hook enforced on prod; Dashuri Admin with separate staff accounts (email + password + authenticator) |
| 9 Dec | QA pass; saved hosts, exit popup, reel double-tap like; Razorpay live keys, with a real ₹1 payment proven; Razorpay tab in the app |
| 10 Dec | Payouts live (5% fee); money-audit fixes; **Economy V2** shipped (prod migrated, API live, app 0.1.0+31 on Play, 8 new Play products); old Play products deactivated; no-refund policy decided |

---

## 3. System architecture

```
 Android app (Flutter)      Web app (React)       Admin console (React)
        │                         │                         │
        │  HTTPS + JSON (OpenAPI api/openapi/dashuri.v1.yaml)│
        ▼                         ▼                         ▼
 ┌──────────────────────────────────────────────────────────────────┐
 │  Go API on Google Cloud Run (dashuri-api, asia-south1)           │
 │  modular monolith · ledger-first · 28 scheduled jobs             │
 └───┬───────────┬────────────┬────────────┬────────────┬──────────┘
     │           │            │            │            │
 Supabase    Firebase      Stream       Razorpay /   Cloudflare R2
 Postgres +  Auth (phone   (video calls, Google Play  (Reels media)
 Realtime +  OTP), FCM     moderation)  Billing      + Cloud Run job
 Storage     push,                                    (ffmpeg)
             Hosting
```

| Layer | Technology |
|---|---|
| Mobile app | Flutter (Dart ≥ 3.9, Flutter ≥ 3.35), Melos monorepo, Android first |
| Backend | Go 1.25, one binary with `api` and `worker` commands; standard library HTTP, `pgx/v5` for Postgres, `golang-jwt` + `keyfunc` for JWT/JWKS |
| Database | Supabase Postgres, 40 SQL migrations, row-level security, a double-entry ledger |
| Auth | Firebase phone OTP → exchanged for a Dashuri session; Supabase JWTs verified by JWKS |
| Realtime | Supabase Realtime, one shared channel per topic |
| Video | Stream Video (`stream_video_flutter`), 720p, server-side metering by webhooks |
| Payments | Razorpay (live: UPI, cards, netbanking) and Google Play Billing |
| Payouts | Manual UPI/bank payouts by staff, recorded in the ledger (RazorpayX adapter ready for later) |
| Media | Cloudflare R2 (Reels, S3-compatible SigV4) + Cloud Run job with ffmpeg; Supabase Storage for photos and verification evidence |
| Push | Firebase Cloud Messaging (chat messages and saved-host online alerts; never calls) |
| Hosting | Google Cloud Run (API), Cloud Run jobs (media, backups), Cloud Scheduler, Firebase Hosting (admin console), Netlify (website) |
| CI | GitHub Actions `validate.yml` → `scripts/validate.sh` on every push |
| **Redis** | **Not used.** Rate limits, idempotency keys, job claims and presence all live in Postgres, which keeps costs low and leaves one source of truth |

**Cloud projects**
- **Production:** GCP `dashuri-prod`, region asia-south1 (Mumbai), with Supabase `qrexseposyzqzjpyxslv`.
- **Development:** GCP `dashuri-dev`, with Supabase `aesecwotyjtmmrexogiy`.

---

## 4. Repository layout

```
dashuri_mvp/
├── apps/
│   ├── mobile/        Flutter Android app (flavours: development, staging, production)
│   ├── admin/         Admin console (React 18 + Vite + TypeScript)
│   ├── web/           Customer web app (React + Supabase JS + Firebase)
│   ├── website/       Public marketing site + policies (static, Netlify)
│   └── legal-site/    Legal pages (privacy, refunds)
├── packages/          Flutter packages (Melos)
│   ├── core, network, storage, supabase, navigation, design_system, lints
│   └── features/      auth, chat, discovery, host, location, notifications, profile,
│                      purchases, reels, safety, settings, video_call, wallet, (free_call: retired)
├── backend/           Go: cmd/api, cmd/worker, internal/{modules, adapters, platform, jobs, wiring}
├── supabase/migrations/   40 SQL migrations
├── api/openapi/       OpenAPI contract (dashuri.v1.yaml)
├── infrastructure/    Cloud Run service yaml, Firebase blocking function, backup job
├── scripts/           validate, prod setup, secrets entry (hidden input), backups, restore
├── docs/              architecture, finance, payments, release, reels, guides, UI/UX
├── design/, marketing/, simulation/, spikes/
```

---

## 5. Mobile app (Flutter)

### 5.1 Architecture
- **Clean architecture in each feature package:**
  - `domain` holds entities and use cases;
  - `data` holds data sources, models and repositories;
  - `application` holds BLoC/Cubit state;
  - `presentation` holds pages and widgets.
- The lint and dependency rules are enforced: features never import each other, and they talk through `core` and `navigation`.
- **State:** `flutter_bloc` (BLoC and Cubit), `equatable`.
- **Dependency injection:** `get_it`.
- **Routing:** `go_router`, with route paths in the `navigation` package.
- **Network:** `dio`, with auth refresh, problem-type errors (`urn:dashuri:problem:<code>`) and idempotency keys on money calls.
- **Storage:** `flutter_secure_storage` for tokens, `shared_preferences` for settings.
- **Build flavours:** `main_development.dart`, `main_staging.dart` and `main_production.dart`, each with `config/<env>.json` (`--dart-define-from-file`). Feature flags live in that config: in-call chat, gifts, arrival photos, reels, payouts, in-app purchases, user-choice billing.

### 5.2 Main packages used
`firebase_core`, `firebase_auth`, `firebase_messaging`, `supabase_flutter`, `stream_video_flutter`, `in_app_purchase` (+ Android), `razorpay_flutter`, `camera`, `image_picker`, `flutter_image_compress`, `video_player`, `geolocator`, `permission_handler`, `flutter_local_notifications`, `google_fonts`. For tests: `bloc_test`, `mocktail`.

### 5.3 Features and screens
| Area | What it does |
|---|---|
| **Auth & onboarding** | Phone number → Firebase OTP (with Play Integrity, so no reCAPTCHA page) → 18+ birthday gate → profile → experience → community rules → permissions |
| **Discover** | Online hosts with price per minute, languages, level and Verified badge; filters, sort and paging; online count; Diamond balance pill |
| **Host profile** | Photos, about, level, price, Video call button; save the host; report or block |
| **Saved hosts** | List of favourites, with a push alert when a saved host comes online |
| **Video call** | Ringing, accept or decline, 720p video, mic/camera toggles, live "price · used" pill, low-balance warning, auto-end at zero, report button, call summary. **Background:** 45 s hold with a countdown notification and paused billing, then hang-up |
| **In-call chat** | A per-call session chat that joins the normal chat after the call |
| **Gifts** | Gift tray during calls; animations; insufficient-balance path to Buy |
| **Chat** | Conversations, privacy, contact-detail filter, rude-word filter, two-pane layout on tablets, push notifications |
| **Reels** | Vertical feed, each video shown whole in its own aspect ratio, hold to pause, double tap to like, next 2 preloaded, official guide reels first and only once |
| **Wallet & purchases** | Balance, history, Buy Diamonds with **Google Play** and **Razorpay** tabs, checkout, payment result, recovery of unfinished Play purchases |
| **Host mode** | Start hosting with no approval; go online / offline (heartbeat); arrival selfie with the in-app camera; read-only "My price" page with the level table; dashboard; earnings (on hold / available); withdraw to UPI or bank with a checklist and the 5% fee; Verified Host application (face video + live photo); host Reels tab; calls list |
| **Safety** | Report, block, appeals, strikes, suspension notices |
| **Settings** | Consents, legal pages, log out, account deletion (7-day grace), data export |
| **Location** | Opt-in coarse city only; coordinates are never stored |
| **Exit popup** | Confirms before leaving the app from Home |

### 5.4 Design system and UI/UX
- **Brand palette:** burgundy (`burgundy50`–`burgundy900` tokens) with neutral tones. Colours are defined as tones, so **Dark Mode** follows the system theme, and a **contrast auditor** checks WCAG contrast in tests.
- **Fonts:** **Instrument Serif** for headings (an editorial feel), **Manrope** for the interface text (Google Fonts).
- **Components:** buttons, cards, pills, banners, sheets, empty and error states, loading skeletons. Responsive layouts (phone, tablet two-pane) live in `design_system/responsive`.
- **Accessibility pass (23 Nov):** semantic labels, 48 dp touch targets, text scaling, focus order, no colour-only meaning.
- **Copy:** plain, short and honest. Errors say what happened and what to do next. Money screens always say when Diamonds are added ("only after the payment is verified").
- **App icon, Play listing art and screenshots:** in `docs/play-store/`.

---

## 6. Backend (Go)

### 6.1 Shape
- **Modular monolith.** Each module in `internal/modules/*` owns its HTTP handlers, service, ports (interfaces) and rules. Adapters in `internal/adapters/*` implement those ports for the outside world, and `internal/wiring` / `internal/app` connect them.
- **Platform packages:** `auth` (JWT/JWKS, roles), `config` (strict env validation), `db`, `httpx`, `apperr` (problem+json errors), `idempotency`, `ratelimit` (Postgres), `logging` (structured `slog`), `clock`, `routing`.
- **About 200 HTTP routes** under `/v1/...`, described in the OpenAPI contract.
- **Two commands:** `cmd/api` (HTTP) and `cmd/worker`. In production, Cloud Scheduler calls the API once a minute, and that tick runs the due jobs.

### 6.2 Modules
| Module | Purpose |
|---|---|
| `phoneauth`, `accounts`, `keyset` | Phone OTP session exchange, accounts and roles, signing keys |
| `staff` | Dashuri Admin staff accounts (email + password + authenticator), strictly separate from app accounts |
| `discovery`, `location`, `levels` | Host listing and ranking, coarse city, host levels |
| `hosts` | Hosting, online sessions, arrival photos, verification, call limit, prices |
| `calls` | Call lifecycle, presence, away and hold, per-second settlement |
| `chat`, `textfilter`, `notifications` | Messages, contact-detail and rude-word filter, FCM push |
| `economy`, `ledger`, `wallet` | Rule sets (Economy V2), double-entry ledger, balances and history |
| `purchases` | Google Play verification and consumption, Razorpay orders/webhooks/refunds, catalogue, reconciliation |
| `payouts` | Withdrawals, 5% fee, manual payout workflow, RazorpayX (ready) |
| `gifts` | Catalogue, sending, limits (6 per minute, 1M Diamonds per 24 h) |
| `reels`, `reelsrank` | Upload, processing, moderation, feed ranking, guide reels |
| `moderation`, `safety` | AI checks, strikes, suspensions, reports, blocks, appeals, grievances |
| `admin` | Staff APIs for the console |

### 6.3 Adapters (outside services)
`postgres`, `supabase`, `firebase` (ID-token verify), `fcm` (push), `stream` (video), `streammod` (Stream moderation), `googleplay` (Android Publisher API, RTDN, voided purchases), `razorpay` (orders, payments, refunds, webhooks), `manualpayout`, `r2` (Cloudflare R2, SigV4), `cloudrun` (start the media job), `ffmpeg`, `sightengine` (optional nudity checks), `cashfree` (kept, not used), `mux` (old Reels provider, replaced by R2).

### 6.4 Scheduled jobs (28)
Settle stale calls · mark offline hosts · release Bean holds · reconcile the ledger · reconcile payouts · reconcile Razorpay payments · poll Razorpay orders · poll voided Play purchases · sync host prices to levels · saved-host online alerts · expire promo Diamonds · execute account deletions · purge idempotency keys · purge arrival photos · purge verification evidence (180-day hold) · moderation for missing frames · Reels: process media, moderate, reconcile uploads, purge media, account cleanup · Play alternative-billing report · RazorpayX payout sync · Cashfree poll (off) · daily, fast and ten-minute housekeeping groups · panic check. Every run is recorded in `platform.job_runs`, and failures trigger email alerts.

### 6.5 The ledger (how money is kept correct)
- **Double-entry:** every movement is one journal entry whose postings add up to zero. Balances are never edited directly.
- **Accounts per user:** purchased Diamonds, promo Diamonds, Beans held, Beans available, Beans payout-pending. **System accounts** record issued, consumed, paid-out and fee money.
- **Rule-set version** on every entry (for example `2026-12-10-economy-v2`), so old calls and gifts stay explainable.
- **Idempotency keys** on every money action. A replay returns the first result and never posts twice.
- **Database CHECKs** stop wallets from going negative.
- **Diamond reservations** hold a live call's Diamonds, so a refund can't take Diamonds that are mid-call.
- **Refund handling:** Google Play RTDN and the voided poll, plus Razorpay webhooks and reconciliation, remove unspent Diamonds. Spent Diamonds are recorded as a shortfall. Guards stop double refunds and the reuse of a UTR (bank reference).

---

## 7. Payments and payouts

### 7.1 History of payment providers
| Provider | Outcome |
|---|---|
| Google Play Billing | Integrated 24 Nov; worked on prod on 1 Dec (old products); new Economy V2 products created 10 Dec. Google still reports "item could not be found" for the new products, probably because they are only hours old |
| Cashfree | Built, then **rejected** for production (restricted business category) |
| PayU | Prototype rail for the web app (29 Nov), kept as a patch |
| **Razorpay** | Chosen 30 Nov ("Approach B"). **Live** since 9 Dec: real UPI payments proven on prod; fixed outbound IP; webhooks and reconciliation |
| Google user-choice billing | Built behind a flag; blocked until the D-U-N-S number and an organisation Play account |
| RazorpayX payouts | Adapter ready; manual payouts are used today |

### 7.2 Purchase flow (Razorpay)
1. The app or web shows the packs from `/v1/purchases/packages` (direct amount = 63 per ₹1 + bonus).
2. `POST /v1/purchases/orders` → the server creates a Razorpay order (and checks the amount and age eligibility).
3. Razorpay Checkout (UPI, card, netbanking) → `verify` with the signature, and the webhook in parallel.
4. The server checks the amount, then posts `purchase_credit` in one transaction → the balance updates through realtime.
5. A reconciliation job repairs any missed credit or refund.

### 7.3 Purchase flow (Google Play)
1. The app queries Play for the product prices and launches the Play sheet (obfuscated account ID = a hash of the user ID).
2. The purchase token goes to the server → verified with the Android Publisher API → Diamonds credited → the token is consumed on the server.
3. Unfinished purchases are recovered at the next app start. Refunds arrive through RTDN (Pub/Sub) and a voided-purchase poll.

### 7.4 Payout flow
1. Beans are held for 7 days, then the release job makes them available.
2. A verified host requests a withdrawal (UPI ID, or bank + IFSC stored with AES-GCM encryption). The 5% fee is shown first.
3. Staff pay it manually from the SBI current account and enter the UTR in the console. The UTR-reuse guard blocks duplicates.
4. The ledger moves the Beans from payout-pending to paid-out and books the fee separately. The host sees Paid.

---

## 8. Video calls (Stream)
- **Stream Video SDK** in the app, at **720p** with the front camera. The server creates calls and issues tokens.
- **Server-side metering:** billing starts only when both sides are connected and pauses while one side is away or disconnected. Settlement is per second at the call's locked price.
- **Presence:** heartbeats, away check-in, and a 45 s background hold with an Android countdown notification.
- **Moderation:** Stream's nudity checks on call frames (enabled on prod), plus reports from inside the call and an evidence window.
- **Limits:** unverified hosts get 5 connected calls in their lifetime; low-balance warning; auto-end at zero.
- **No call push:** hosts must have the app open to be online.

---

## 9. Reels
- Hosts upload short videos. The upload goes straight to **Cloudflare R2** (S3-compatible, pre-signed).
- The API starts the Cloud Run job **`reels-process-media`**, which uses **ffmpeg** to make streaming renditions and a poster. Our own pipeline replaced **Mux** to save cost.
- **Moderation:** an AI check where configured; otherwise **every reel waits for staff approval** in the console, which is how prod runs today.
- **Feed:** ranking in `reelsrank`; the official **Dashuri guide account's** 9 guide reels play first, once each.
- **Guide videos:**
  - recorded voice;
  - app screens captured with Flutter widget tests;
  - Blender EEVEE renders at 1080×1920, assembled with ffmpeg;
  - music generated in code, so it is licence-free;
  - faces from Higgsfield.

---

## 10. Safety, moderation and trust
- **18+ only:** a birthday gate, and the Verified badge reviewer can reject anyone who looks under 18 and suspend them.
- **Open hosting:** anyone 18+ can host without approval, and no ID is collected. The **Verified Host** badge needs a face video plus a live photo checked by staff. AI-generated profile photos are refused.
- **Chat filter:** contact details and rude words. **AI photo/video checks.** **5-strike suspension.** Reports, blocks, appeals and a grievance officer flow.
- **SMS abuse guard:** a Firebase blocking function `beforesmssent` lets each number receive at most 3 OTP codes per IST day (enforced on prod).
- **Data:** location only as a city; verification evidence kept for 180 days then purged; account deletion after a 7-day grace; data export.
- **Security review** done at the MVP stage, with the findings fixed. Supabase security advisors were cleaned up: `search_path` pinned, functions locked down, policies set.

---

## 11. Admin console and staff
- **`apps/admin`:** React 18 + Vite + TypeScript, hosted at **dashuri-admin.web.app** (Firebase Hosting on `dashuri-prod`).
- **Dashuri Admin staff accounts:** email + password + authenticator app (TOTP), with roles (owner, admin, moderator, finance). They are completely separate from app accounts.
- **Pages:**
  - host verification review;
  - photo, reel and arrival-photo review;
  - reports and appeals, strikes;
  - gifts catalogue (prices in multiples of 5);
  - finance: payments, refunds, Play reports, reconciliation, payouts with UTR entry, dual-control ledger adjustments;
  - audit log.
- **Safeguards:** staff cannot review, verify or refund their own content or purchases.

---

## 12. Web app and website
- **`apps/web`:** a React customer web app (Supabase JS + Firebase phone sign-in). It sells Diamonds through Razorpay at the direct (higher) amount. It is not yet hosted publicly (#35).
- **`apps/website`:** the public marketing site with policies (privacy 1.2 names Cloudflare; terms; host agreement v1.1; community rules; refunds), on **Netlify** (`dashuri.netlify.app`) with security headers.
- **`apps/legal-site`:** legal pages.

---

## 13. Operations
| Area | Setup |
|---|---|
| Deploy | `gcloud builds submit` → image in Artifact Registry → `gcloud run services update --no-traffic --tag` → smoke test → move traffic. Migrations always run **before** the API. Every revision can be rolled back to the previous one |
| Current prod API | Revision `dashuri-api-00034-wex` (Economy V2) |
| Secrets | Google Secret Manager; the founder types secrets into scripts with hidden input (`scripts/prod-secret.sh`, `prod-r2-secrets.sh`); they never pass through chat |
| Backups | Nightly `pg_dump` Cloud Run job at 03:00 IST → `gs://dashuri-prod-db-backups` (about ₹25/month); restore script `scripts/db-restore.sh` |
| Alerts | Cloud Monitoring emails on API errors, job failures and webhook failures |
| Scheduler | One Cloud Scheduler tick per minute (free tier) |
| CI | GitHub Actions: Flutter analyze + tests, Go vet + race tests, real-Postgres integration tests, migration invariants |
| Cost policy | Free tiers first; nothing paid without the founder's yes |

---

## 14. Testing and quality
- **Flutter:** about 1,300 unit, widget and BLoC tests across 21 packages (for example: host 284, purchases 88).
- **Go:** unit tests with `-race`, plus a **real-Postgres integration suite** (41 packages green). It covers money edge cases: refunds during live calls, double refunds, the UTR guard, release starvation, and the Economy V2 rules.
- **Admin console:** Vitest + Testing Library (63 tests).
- **Migrations:** 17+ invariant checks; the migration history on prod matches the repo.
- **Process:** the developer runs every automated and emulator test and writes a QA report (for example `docs/release/QA_REPORT_2026-12-09.md`). The founder does only the final two-phone acceptance test, using `docs/release/Dashuri_two_phone_checklist_+31.pdf`.
- **Contrast auditor** for Dark Mode, and a UI/UX audit hook.

---

## 15. Google Play
- **App:** `com.bkenterprises.dashuri`, personal developer account (BK Enterprises).
- **Tracks:** Internal testing has **0.1.0+31**; Closed testing (Alpha) has +28.
- **One-time products:**
  - 8 Economy V2 Diamond packs (`diamonds_1020` … `diamonds_307855`), India only, active;
  - the 6 old packs are deactivated, not deleted.
- **Play Integrity** is linked, so OTP sign-in skips reCAPTCHA.
- **Waiting on:**
  - D-U-N-S number → organisation account (exempt from 12 testers × 14 days; unlocks user-choice billing);
  - trader status (due Feb 2027);
  - Data safety update, 18+ rating, real screenshots.

---

## 16. Founder decisions on record
- Economy V2 (63 Diamonds per ₹1, level prices, 0.6 Beans per Diamond, Play packs at 85%).
- No TDS, no PAN; full payout minus a 5% processing fee.
- No automatic refunds. Refunds only with proof, judged by staff. Hosts are never charged back; Dashuri absorbs the loss.
- Gifts, in-call chat and arrival photos on at launch.
- Open hosting; the Verified badge comes from a face video + live photo; 5-call limit for unverified hosts.
- No push for calls (chat and saved-host alerts only).
- Free Call Card removed.
- Founder is the only staff member at launch.
- Final clean wipe of all prod test data at launch, with a plan, his yes and a backup first.

---

## 17. What is still open (production checklist: 29 of 41 done)
- **#21** user choice billing · **#22** GST rate (CA) · **#30** identity vendor later
- **#31** two-phone QA · **#32** release build from a clean checkout · **#35** host the web app
- **#36** website items · **#38** lawyer review · **#39** 12 testers × 14 days
- **#40** Play declarations · **#41** screenshots + reviewer accounts · **#42** release

Also open: Google Play purchase of the new products (waiting on Google), and the founder's two-phone test of +31.

---

## 18. Where to look next
| Need | File |
|---|---|
| Architecture in depth | `docs/architecture/` (backend, Flutter, database, ledger, video calls, security, testing) |
| Money rules and models | `docs/finance/`, `docs/dashuri_monetization_math.md` |
| Payments | `docs/payments/RAZORPAY.md`, `docs/payments/MANUAL_PAYOUTS.md`, `docs/mvp/PLAY_BILLING_SETUP.md` |
| Releases and QA | `docs/release/` |
| Reels | `docs/reels/` |
| Earlier history | `docs/DASHURI_JOURNEY.md`, `docs/DASHURI_DEVELOPMENT_TO_DATE.md`, `docs/CLAUDE_HANDOVER_2026-12-08.md` |
