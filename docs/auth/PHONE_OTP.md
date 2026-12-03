# Phone sign-in (OTP): Firebase phone auth + daily limit

Built 1 Dec 2026. Real SMS sign-in for the MVP without our own DLT
registration: **Firebase phone authentication** sends and checks the code,
limited to **3 SMS per phone number per day**. The Go API turns a verified
number into a normal **Supabase session**, so nothing after sign-in changes.

(A Message Central version exists only on the local branch
`experiment/message-central-otp`; it will not ship. BSNL DLT + MSG91 remains
the long-term production option once the ₹5,900/year DLT fee makes sense.)

## How it works

```
App/Web ──POST /v1/auth/phone/allowance {phone}─▶ Go API: count 1 SMS for this
        ◀── {allowed, remaining_today}             number today (429 otp_daily_limit
                                                   after 3; IST day)
App/Web ──Firebase: send code / check code──▶ Firebase ID token (phone_number claim)
App/Web ──POST /v1/auth/phone/session {id_token}▶ Go API: verify token with Google keys
                                                   (aud/iss = Firebase project, phone
                                                   sign-in) → find/create Supabase user
                                                   → random one-time password → password
                                                   grant → session
        ◀── {access_token, refresh_token, …} → client setSession; Firebase signOut
```

- **Daily limit:** `identity.sms_daily_allowance` (migration
  `20261201000200`), keyed by a SHA-256 of the number, one row per number per
  IST day; `identity.take_sms_allowance` increments atomically and refuses the
  4th. Numbers in `OTP_UNLIMITED_NUMBERS` (Firebase test numbers, no real SMS)
  are not counted. A per-IP limit (in memory) also applies.
- **Hard limit (checklist #17, built 3 Dec, not deployed):** see *Hard limit*
  below. Until it is live, the limit is enforced by our API, which the
  official app and web always call first; a modified client could call
  Firebase directly.
- **Session:** the API verifies the Firebase ID token (RS256, Google's
  securetoken keys, `aud` and `iss` = Firebase project id, `sign_in_provider`
  = phone, `phone_number` present), accepts only +91 mobiles, then uses the
  Supabase Auth admin API (find the user via `identity.auth_user_id_by_phone`,
  migration `20261201000100`, or create it with the phone confirmed; set a
  fresh random password; password grant). The password is never stored.

Code: `backend/internal/modules/phoneauth`, `backend/internal/adapters/firebase`,
`backend/internal/adapters/supabase/authadmin.go`,
`backend/internal/adapters/postgres/phoneauth_repo.go`; app
`apps/mobile/lib/app/platform/firebase_phone_otp.dart`,
`packages/supabase/lib/src/supabase_session_gateway.dart`; web
`apps/web/src/auth/firebasePhone.ts`, `apps/web/src/auth/AuthContext.tsx`.

## Hard limit: Firebase "before SMS sent" blocking function (#17)

Firebase calls the function `beforesmssent`
(`infrastructure/firebase-functions/`, Node 22, asia-south1) before every
sign-in SMS. The function calls `POST /internal/auth/before-sms {phone}` on
the API with a Google ID token for its own service account; the API checks
the token (audience + service-account email, same as the scheduler tick) and
answers 204 (send) or 429 `otp_daily_limit` (refuse). The function then
blocks the SMS with `resource-exhausted`.

- **One counter, never twice.** With `SMS_HOOK_ENFORCED=true` the hook counts
  each SMS and `/v1/auth/phone/allowance` only looks (`peek_sms_allowance`,
  migration `20261207000200`), so the app still shows "N left today" and old
  builds still work. With it false the hook only looks and logs, and the
  allowance endpoint counts as before.
- **Fails open.** If the API is down or slow (Firebase allows 7 s; the
  function waits 4 s), the SMS is sent and an error is logged. Firebase's
  project SMS quota and the India-only region policy are the backstop.
- Only sign-in/sign-up SMS are checked (not MFA).

| Where | Setting |
|---|---|
| API | `SMS_HOOK_AUDIENCE` (the API URL), `SMS_HOOK_SERVICE_ACCOUNT` (the function's service account email), `SMS_HOOK_ENFORCED` (default false). Audience and account must be set together. |
| Function | params `DASHURI_API_URL`, `SMS_HOOK_SERVICE_ACCOUNT` (`.env.<project>` at deploy) |

Rollout (each step needs approval): migration → API with audience + account
(not enforced) → create the service account and deploy the function →
register it under Authentication → Settings → Blocking functions → *Before
SMS sent* → confirm "before-sms hook (not enforced)" log lines for real sign-ins
→ set `SMS_HOOK_ENFORCED=true`. Cost: Cloud Functions 2nd gen free tier (2M
invocations/month); one call per SMS.

## Error codes

| HTTP | code | Meaning |
|---|---|---|
| 429 | otp_daily_limit | this number used today's 3 codes |
| 429 | rate_limited | too many requests from this IP |
| 422 | validation_failed | not an Indian mobile |
| 401 | unauthenticated | Firebase token invalid or expired |
| 403 | account_banned | banned in Supabase Auth |
| 503 | otp_not_configured / otp_session_unavailable | config missing / Supabase failed |

Firebase client errors map to `otp_invalid`, `otp_expired`, `rate_limited`,
`otp_provider_unavailable` in the app and web.

## Configuration

Backend (Cloud Run):

| Variable | Secret | Notes |
|---|---|---|
| `FIREBASE_PROJECT_ID` | no | `dashuri-dev` |
| `SUPABASE_AUTH_ADMIN_KEY` | yes | already in Secret Manager |
| `OTP_DAILY_LIMIT_PER_NUMBER` | no | default 3 |
| `OTP_UNLIMITED_NUMBERS` | no | Firebase test numbers, comma-separated |

App (`--dart-define`, public identifiers from the Firebase Android app):
`DASHURI_FIREBASE_API_KEY`, `DASHURI_FIREBASE_APP_ID`,
`DASHURI_FIREBASE_PROJECT_ID`, `DASHURI_FIREBASE_MESSAGING_SENDER_ID`.
Without them the app uses Supabase's built-in SMS.

Web (Vite, from the Firebase web app): `VITE_FIREBASE_API_KEY`,
`VITE_FIREBASE_AUTH_DOMAIN`, `VITE_FIREBASE_PROJECT_ID`, `VITE_FIREBASE_APP_ID`.

## Firebase console setup (founder)

1. https://console.firebase.google.com → **Add project** → choose the existing
   Google Cloud project **dashuri-dev** (it already has billing, which phone
   auth requires). Skip Google Analytics.
2. **Build → Authentication → Get started → Sign-in method → Phone → Enable.**
   Under *Phone numbers for testing*, add e.g. `+91 99999 99999` / `123456`
   (no SMS, free).
3. **Authentication → Settings → SMS region policy:** *Allow* only **India**.
4. **Project settings → Your apps → Add app → Android**:
   package `com.bkenterprises.dashuri`; add SHA certificates:
   - upload key SHA-1 `6d:d5:f4:88:d1:11:7b:6f:4d:b4:2b:4a:48:31:b8:f7:db:56:47:56`
   - upload key SHA-256 `85:c6:17:f9:0a:fa:dd:ac:35:4e:90:17:e4:30:f0:cf:05:2c:1e:63:c2:15:f9:a3:2f:84:b3:9e:ec:c6:36:1e`
   - Play app signing key SHA-1 and SHA-256 (Play Console → Test and
     release → App integrity → App signing) for Play-installed builds.
   - For the sideloaded demo build also add a second Android app
     `com.bkenterprises.dashuri.rzpdemo` with the same upload-key SHAs.
   Note the app's **App ID**, **API key**, **Project number** (sender id).
5. **Add app → Web**: note `apiKey`, `authDomain`, `appId`. Under
   Authentication → Settings → **Authorized domains**, add the web app's domain.
6. In Google Cloud (dashuri-dev), set a **budget alert** (e.g. ₹100) on
   billing, so any unexpected SMS cost is noticed.

## Going live (each step needs approval)

1. Apply migration `20261201000200_phone_sms_daily_allowance.sql` to the hosted DB.
2. Deploy a 0%-traffic revision with `FIREBASE_PROJECT_ID`, the
   `SUPABASE_AUTH_ADMIN_KEY` secret and `OTP_UNLIMITED_NUMBERS`; smoke-test the
   allowance endpoint (3 then 429) and the session endpoint (needs a real
   Firebase ID token: test via the app with a Firebase test number).
3. Build the APK with the `DASHURI_FIREBASE_*` defines; real-number test.
4. Move traffic.
