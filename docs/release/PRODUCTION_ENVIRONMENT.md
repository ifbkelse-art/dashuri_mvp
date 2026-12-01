# Production environment (#2, #3, #4)

The founder's decisions (1 Dec 2026):
- a separate Google Cloud project, `dashuri-prod`;
- a new Supabase project;
- a new Firebase project on `dashuri-prod`;
- a new Stream app.

Development stays as it is: `dashuri-dev` and Supabase `dashuri`.

| Piece | Development | Production |
|---|---|---|
| Google Cloud project | `dashuri-dev` | `dashuri-prod` (number 72063431127), same billing account and budgets |
| Supabase | `dashuri` (`aesecwotyjtmmrexogiy`) | `dashuri-prod` (`qrexseposyzqzjpyxslv`), Mumbai, free plan |
| Firebase (phone OTP, push) | `dashuri-dev` | `dashuri-prod` |
| Stream (video) | current app | new app |
| Cloud Run | `dashuri-api` | `dashuri-api` in `dashuri-prod`, with `DASHURI_ENV=production` |
| Images | `cloud-run-source-deploy` | Artifact Registry `asia-south1/dashuri` in `dashuri-prod` |
| Play app | `com.bkenterprises.dashuri`, same app. Testing builds use dev; release builds use prod | |

To make room on Supabase's free plan, the unrelated project `youarenotalone-staging` was **paused** (founder choice). Its data is kept, and it can be restored from the Supabase dashboard.

## Status

- [x] GCP project `dashuri-prod` created, billing linked.
- [x] APIs enabled: Run, Cloud Build, Artifact Registry, Secret Manager, Cloud Scheduler, FCM.
- [x] Artifact Registry repository `dashuri` created.
- [x] Supabase project `dashuri-prod` created.
- [x] Database: 26 migrations, `api_service` login, `database-url` secret (1 Dec 2026; security advisor clean).
- [x] Supabase Auth: sign-ups off, email off, phone on (placeholder Twilio), anonymous off; secret key `dashuri_api` stored as `supabase-secret-key`. Verified 1 Dec: admin create + password sign-in OK, public signup 422.
- [x] Firebase on `dashuri-prod` (1 Dec): Identity Platform, Phone on, SMS region India only; Android app `1:72063431127:android:80522e4e7eb7837f6d5b92` with upload + Play signing fingerprints (SHA-1/256); Android API key restricted to the package + both SHA-1s (#18 for prod).
- [x] Stream production app `dashuri-prod` (1 Dec): API key `n6mz9v9jkks7` (public), secret stored as `stream-api-secret`; placement gcp-asia-south1; key/secret pair verified.
- [x] Secrets: `database-url`, `supabase-secret-key`, `stream-api-secret`, `play-service-account` in `dashuri-prod`; runtime account can read them.
- [x] Database: all 28 migrations (2 Dec 2026), including job runs, security hardening and moderation (84 starter terms, strike limit 5).
- [x] Backend deployed (2 Dec 2026): image `prod-7266566`, revision `dashuri-api-00001-2z4`, `https://dashuri-api-72063431127.asia-south1.run.app`, `/readyz` 200, protected routes 401. Min 0, max 2, 256 MiB.
- [x] Scheduler: `dashuri-jobs-tick` (every minute); a manual run completed all 22 jobs OK.
- [x] FCM push: `FCM_CREDENTIALS=metadata`, `FCM_PROJECT_ID=dashuri-prod`.
- [x] Production app config `apps/mobile/config/production.json` (git-ignored; real API URL, Supabase, Firebase values).
- [x] Play RTDN (2 Dec 2026): Play allows one topic per app, so a second push subscription `play-rtdn-push-prod` on the dev topic `play-rtdn` delivers to the production URL (OIDC as `dashuri-rtdn-push@dashuri-dev`, which is `PLAY_RTDN_SERVICE_ACCOUNT` in production, revision `00002-ngt`). Test notification returned 204; no-token request returns 401. Production also receives dev-app notifications; unknown purchases are ignored.
- [x] Stream webhook (2 Dec 2026): set through the API as an event hook on the production app: `https://dashuri-api-72063431127.asia-south1.run.app/v1/webhooks/video/stream` for participant joined/left and call ended/session ended. Stream does not offer track events to webhooks.
- [ ] #4 security review, #8 alerts, #20 Razorpay live.
- Launch flags currently **off** in production: gifts, arrival photos, in-call chat, Reels (decision #28 open). Moderation is **on** (Stream).

## Founder steps

### 1. Database (about 5 minutes)

1. In Supabase, open project **dashuri-prod**.
2. Set a database password: **Database → Settings → Reset database password**. Keep it in your password manager.
3. In a terminal, run:

```bash
cd ~/Development/projects/dashuri_mvp && scripts/prod-db-setup.sh
```

Paste the **database password** when asked; nothing is shown as you type. The script builds the Session pooler address itself, then:
- applies the 26 migrations;
- gives `api_service` a random password;
- stores the connection URL as `database-url` in `dashuri-prod`.

### 2. Supabase Auth settings (dashuri-prod)

- **Authentication → Sign In / Providers:**
  - **Phone:** enabled. Users sign in with phone and a one-time password that the API sets, so the SMS provider fields can stay empty or use dummy values.
  - **Email:** disabled, so sign-up is phone only (#13).
  - **Allow new users to sign up:** OFF. The API creates users through the admin API, which works with sign-ups off; public sign-up is blocked.
- **Project Settings → API Keys:** create a **secret key** named `dashuri_api` (lowercase and underscores only) and store it:

```bash
scripts/prod-secret.sh supabase-secret-key
```

### 3. Firebase on dashuri-prod (about 15 minutes, same as dev)

1. Add Firebase to the existing Google Cloud project **dashuri-prod**.
2. Switch to the Blaze plan, using the same billing account.
3. **Authentication:** upgrade to Identity Platform, enable **Phone**, set the SMS region to **India only**, and set a daily SMS cap (for example 1,000).
4. **Add an Android app:** package `com.bkenterprises.dashuri`. Add the **upload key** SHA-1 and SHA-256 (from `docs/auth/PHONE_OTP.md`) and the **Play App Signing** SHA-1 and SHA-256 (Play Console → Test and release → App integrity).
5. Send me the new **App ID** (`1:72063431127:android:…`). It isn't secret. Leave the Android API key in the console; I'll read it with `gcloud`.

### 4. Stream production app

1. Stream dashboard → **Create app**, name `dashuri-prod`, region India or nearest.
2. Store its keys:

```bash
scripts/prod-secret.sh stream-api-secret
```

Send me the **API key**. It's public (the app uses it), so chat is fine.

### 5. Play service account (same verifier as dev)

```bash
scripts/prod-secret.sh play-service-account --from-dev
```

## Production settings (Claude deploys these)

| Setting | Production value |
|---|---|
| `DASHURI_ENV` | `production` |
| `SUPABASE_URL`, `SUPABASE_JWKS_URL`, `SUPABASE_JWT_ISSUER` | `https://qrexseposyzqzjpyxslv.supabase.co` + `/auth/v1/.well-known/jwks.json` + `/auth/v1` |
| `FIREBASE_PROJECT_ID`, `FCM_PROJECT_ID` | `dashuri-prod`; `FCM_CREDENTIALS=metadata` |
| `OTP_DAILY_LIMIT_PER_NUMBER` | `3`; **`OTP_UNLIMITED_NUMBERS` empty** (#4) |
| `ARRIVAL_PHOTO_AUTO_APPROVE_UNSCANNED` | **`false`** (the server refuses `true` in production) |
| `RAZORPAY_ENABLED` | **`false` until live keys (#20)**. Production refuses `rzp_test_` keys. `RAZORPAY_WEB_CHECKOUT_ENABLED` is decided with #20. |
| `PAYOUTS_ENABLED` | `false` (TDS decision pending), `PAYOUT_PROVIDER=manual` |
| `MODERATION_ENABLED` | **Decision #5.** `true` needs Sightengine keys. `false` turns off automatic nudity checks in calls. |
| `GIFTS_ENABLED`, `ARRIVAL_PHOTOS_ENABLED`, `CHAT_MESSAGE_CONTEXT_ENABLED`, `REELS_ENABLED` | Decision #28 (Reels off until R2) |
| `JOBS_TICK_*` | Tick job in `dashuri-prod`, as in `docs/architecture/SCHEDULED_JOBS.md` |
| `PLAY_RTDN_*` | Add a second push subscription on the Play topic, pointing at the production URL |
| Scaling | min 0, max 2, 256 MiB, request-based CPU. The every-minute tick keeps an instance warm. |

Secrets in `dashuri-prod`:
- `database-url`
- `supabase-secret-key` (used for Realtime, Storage and Auth admin)
- `stream-api-secret`
- `play-service-account` (mounted as a file)
- later: `razorpay-key-secret` and `razorpay-webhook-secret` (live, #20), and Sightengine (#5)

## Decisions still open before production traffic

1. **#5 Nudity checks:** Sightengine keys (paid after the free tier), or `MODERATION_ENABLED=false` with staff review.
2. **#28 Which features ship:** gifts, arrival photos, in-call chat.
3. **#20 Live Razorpay:** until then, production sells Diamonds through Play Billing only.
4. **#9 Backups:** the free plan has no point-in-time recovery. Use a nightly `pg_dump` (to be built) or Supabase Pro.

- [x] Call presence billing (2 Dec 2026): migration `20261205000100_call_presence` applied to production; revision `dashuri-api-00005-hrn` (image `prod-546ca05`). Dev database not yet migrated.
