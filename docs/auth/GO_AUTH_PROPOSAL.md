# Go-owned authentication — investigation and proposal

Status: **PROPOSAL — awaiting founder approval. No code, config or production change has been made.**
Date: 2 Dec 2026. Scope: the decision "Go owns Dashuri identity and sessions; Firebase stays the phone/OTP provider".

Legend used below: **[verified]** read in code/config/logs during this investigation · **[to verify]** needs a spike before we rely on it · **[assumption]** reasoned, not checked.

---

## 1. Current architecture assessment

### 1.1 Sign-in flow today (production, build 0.1.0+12)

```
Flutter ── POST /v1/auth/phone/allowance {phone} ──▶ Go   (daily SMS count, Postgres)
Flutter ── verifyPhoneNumber ─────────────────────▶ Firebase (Play Integrity, SMS)
Flutter ── signInWithCredential(code) ────────────▶ Firebase → Firebase ID token
Flutter ── POST /v1/auth/phone/session {id_token} ▶ Go
             Go verifies the ID token (own JWKS code)
             Go → Supabase Auth admin: find/create user, set random password, password grant
             ◀── Supabase access + refresh token
Flutter ── supabase.auth.setSession(refresh) ─────▶ Supabase Auth (one more round trip)
Flutter ── every API call: Bearer <Supabase JWT> ─▶ Go (verifies via Supabase JWKS)
Flutter ── Realtime private channels (Supabase JWT, RLS on auth.uid()) ▶ Supabase Realtime
```

Measured on production today (Cloud Run log, sign-in at 18:38 IST): allowance 0.25 s · Firebase send **7.0 s** · Firebase verify **3.4 s** · Go session exchange 0.97 s. **[verified]**

### 1.2 Component by component

| Area | What exists | Assessment |
|---|---|---|
| Flutter Firebase phone auth | `apps/mobile/lib/app/platform/firebase_phone_otp.dart`: `verifyPhoneNumber` → `signInWithCredential` → `getIdToken()`; Firebase signed out after the exchange. Auto-retrieved credential is stored but never auto-submitted. | Sound. The client never asserts a user id; it only forwards a Firebase-signed token. **[verified]** |
| Go Firebase verification | `backend/internal/adapters/firebase/idtoken.go`: hand-written JWKS check of RS256 signature, `aud`, `iss`, `exp`, `iat`, `auth_time`, `sub`, `sign_in_provider == phone`, `phone_number`. **Not** the Firebase Admin SDK. | Correct on the claims, but: **no revocation check**, **no recency bound on `auth_time`**, and **no one-time use** — the same ID token can be exchanged for new sessions for up to 1 hour. **[verified]** |
| Session issuance | `backend/internal/adapters/supabase/authadmin.go`: per sign-in, 3–4 sequential HTTP calls to Supabase Auth (lookup → create or **reset the user's password to a random value** → password grant). | Works, but it is slow (~1 s), resets a password on every login, and Go does not own the session: Supabase does. **[verified]** |
| API middleware | `backend/internal/platform/auth`: verifies the Supabase JWT via Supabase JWKS, then loads roles + status from `identity.accounts` **on every request**; `suspended`/`banned` → 403 except routes that allow it (appeals). | Good: suspension takes effect on the next API call. No per-session or per-device concept. **[verified]** |
| Users | `identity.accounts.id` **references `auth.users(id)`**. Phone numbers live only in `auth.users`; three SQL functions read them (`phone_otp_lookup`, payouts, moderation). Account rows are created lazily on first API call. | Supabase Auth is the identity root today. Moving off it needs a phone table of our own and a backfill. **[verified]** |
| Sessions | Only Supabase's own `auth.sessions` / refresh tokens. Not visible in the app, no device list, no revoke-one-device. | Gap vs objective 6. **[verified]** |
| Redis | **None.** `platform/ratelimit` is an in-memory token bucket per Cloud Run instance (its own comment says to move to a shared store). SMS allowance is a Postgres table (`identity.sms_daily_allowance`, SHA-256 of the number). | Gap vs objective 7. Note: Redis is a **new paid or third-party resource** (see §5). **[verified]** |
| Realtime | `packages/supabase/lib/src/supabase_realtime_gateway.dart`: private broadcast channels `user:<id>` and `call:<id>`, authorised by RLS on `realtime.messages` using `auth.uid()` from the Supabase JWT. Go publishes with a service key. | **The hard dependency on Supabase sessions** (see §1.3). **[verified]** |
| Storage | Photos go through Go (`adapters/supabase/photostorage.go`, server key). | No client Supabase Auth dependency. **[verified]** |
| Direct DB access from clients | None found (no PostgREST `.from()` / `.rpc()` in the apps). | Good: all data goes through Go. **[verified]** |
| Web app (`apps/web`) | Firebase phone + `setSession`, same as mobile. | Same migration as mobile. **[verified]** |
| Admin console (`apps/admin`) | `supabase.auth.signInWithOtp` / `verifyOtp` — Supabase Auth's own OTP, a separate path **[verified]**. Which SMS provider Supabase uses for it in production is **[to verify]**. | Must move too, or keep as an explicitly separate staff path for a while. |
| Firebase project | `dashuri-prod`; Play Integrity on; Android-restricted API key; 8 Play/upload SHA certificates registered; no "before SMS" blocking function; no SMS region policy or spend cap set. | Fine for OTP. Region policy (India only) is a cheap anti-fraud win. **[verified / region policy to verify]** |
| Suspension | 5 strikes → `identity.accounts.status = 'suspended'`; checked per request; appeals allowed while suspended. | Supabase refresh tokens and open Realtime channels survive suspension until the token expires. **[verified]** |

### 1.3 Incompatibilities with the current Supabase architecture

1. **Realtime authorisation.** RLS on `realtime.messages` uses `auth.uid()`, which only exists if Supabase Realtime accepts the JWT. A Go-issued token is not accepted unless Supabase trusts Go's signing key. This is the decision gate (§2.4).
2. **FK `identity.accounts.id → auth.users(id)`.** New users would still need an `auth.users` row unless the FK is dropped. Keep the ids — existing users' ids must not change, since every table references them.
3. **Phone numbers live in `auth.users`.** Three SQL functions read them. They need a Dashuri-owned phone table and a backfill.
4. **`auth.uid()` in SQL.** One other function besides the realtime policy uses it (`calls.is_participant`, used only by that policy). Nothing else depends on it.
5. **The admin console signs in with Supabase OTP**, and the web app shares the mobile path.
6. **Supabase session lifetime ≠ Go session lifetime.** During the transition, a user may hold both; revocation must cover both (§8).

---

## 2. Proposed architecture

### 2.1 Principles

- Firebase proves **"this person controls this phone number right now"**. Nothing else.
- Go is the only issuer of Dashuri credentials and the only authority on user id, roles, status and sessions.
- Postgres is the source of truth for users, phone identities, sessions and refresh tokens. Redis (or its Postgres stand-in) holds only short-lived counters and locks; losing it never logs anyone in or out.
- The Firebase Admin SDK verifies **ID tokens**, not OTP codes. OTP code checking, code expiry and code reuse are Firebase's job; we defend the ID-token exchange and the SMS-send step.

### 2.2 Flow

```
1. POST /v2/auth/otp/allowance {phone, device_id}            → limits by phone, IP, device
2. Flutter ↔ Firebase: send + verify code                    → Firebase ID token
3. POST /v2/auth/session {firebase_id_token, device{…}}      → Go:
     a. Admin SDK VerifyIDTokenAndCheckRevoked (sig, iss, aud, exp, iat, revoked)
     b. require sign_in_provider=phone, phone_number, auth_time ≤ 5 min old
     c. one-time use: SHA-256(token) recorded; a second exchange → 409 token_already_used
     d. find or create user by phone (keep existing user ids)
     e. account status: banned → 403; suspended → session allowed but restricted (appeals)
     f. create session row + first refresh token; mint access token
   ◀ {access_token (15 min JWT), refresh_token (opaque, 60-day absolute), session_id, user}
4. API calls: Bearer <Go access token>; middleware checks signature, then
   ONE query: session not revoked + account status/roles (joined)
5. POST /v2/auth/refresh {refresh_token}   → rotate; reuse of an old token revokes the session
6. Realtime: see §2.4
```

### 2.3 Tokens

| | Access token | Refresh token |
|---|---|---|
| Format | JWT, **ES256**, `kid` header | Opaque, 256-bit random, base64url, prefix `drt_` |
| Lifetime | 15 min | Rotated on every use; session absolute expiry 60 days, idle expiry 30 days |
| Claims | `iss=https://api.dashuri.app` (or the Cloud Run URL), `aud=dashuri-api`, `sub=user id`, `sid=session id`, `iat`, `exp`, `jti` | — |
| Stored | Not stored | Only `SHA-256(token)` in Postgres |
| Client storage | Memory | `flutter_secure_storage` (already a dependency of `packages/storage`) |
| Signing key | Private key in Secret Manager; public keys at `GET /.well-known/jwks.json`; rotation by `kid` (old key served until its tokens expire) | — |

Roles and status are **not** put in the token. The middleware already reads them from Postgres per request, so a role change or suspension takes effect on the next call and no token can carry stale privileges.

### 2.4 Realtime — decision gate (Phase 0 spike)

Options, in order of preference:

| Option | How | Pros | Cons |
|---|---|---|---|
| **A. Supabase trusts Go's key** | Go issues a short-lived (5–15 min) **realtime token** (`sub`, `role=authenticated`, `aud=authenticated`) signed with a key imported into Supabase's JWT signing keys. Flutter passes it via `supabase_flutter`'s `accessToken` callback (no Supabase Auth in the client at all). | Keeps the existing RLS policies and Realtime unchanged; small change. | **[to verify]** that Supabase lets us import our own private key (or a third-party issuer) on our plan, and that Realtime accepts it. |
| B. Go proxies realtime | Flutter opens a WebSocket/SSE to Go; Go relays the user's channels. | Supabase disappears from the client entirely. | Bigger build; long-lived connections on Cloud Run cost instance time (money). |
| C. Keep a Supabase session for realtime only | Go mints both. | Quick. | Two session systems; violates objective 4; revocation is split. **Not recommended.** |

**Recommendation:** spike A on **dev** first (half a day). If it fails, decide between B and a temporary C with you.

### 2.5 Firebase Admin SDK

- Add `firebase.google.com/go/v4` (Go Admin SDK) using **Application Default Credentials** of the runtime service account `dashuri-api-runtime`. No key file is created or shipped anywhere; nothing touches Flutter.
- IAM: the runtime SA needs permission to read Firebase Auth users for the revocation check (`roles/firebaseauth.viewer` or narrower). **[to verify]** exact role. This is an IAM change on `dashuri-prod` — I'll ask before making it.
- `VerifyIDTokenAndCheckRevoked` adds one Google call per sign-in (not per API request). Sign-in-only cost is acceptable.
- The existing hand-written verifier stays as a unit-tested fallback for development without credentials.

---

## 3. API endpoint specifications

All under `/v2/auth`. Errors use the existing problem format. Every endpoint is rate-limited (§5).

| Method & path | Auth | Request | Success | Errors |
|---|---|---|---|---|
| `POST /v2/auth/otp/allowance` | none | `{phone, device_id}` | `200 {remaining}` | `400 invalid_phone`, `429 otp_daily_limit` / `rate_limited` |
| `POST /v2/auth/session` | none | `{firebase_id_token, device:{id, platform, model, app_version}}` + `Idempotency-Key` | `200 {access_token, expires_in, refresh_token, session_id, user:{id, status, roles}}` | `401 invalid_firebase_token`, `401 firebase_token_revoked`, `401 firebase_token_stale` (auth_time > 5 min), `409 token_already_used`, `403 account_banned`, `429` |
| `POST /v2/auth/refresh` | none | `{refresh_token}` | `200 {access_token, expires_in, refresh_token}` | `401 refresh_invalid`, `401 refresh_reused` (session revoked), `401 session_revoked`, `401 session_expired`, `403 account_banned` |
| `POST /v2/auth/logout` | Bearer | — | `204` (revokes the current session) | `401` |
| `GET /v2/auth/sessions` | Bearer | — | `200 [{id, device, created_at, last_used_at, current}]` | `401` |
| `DELETE /v2/auth/sessions/{id}` | Bearer | — | `204` (only your own sessions; others → 404) | `401`, `404` |
| `POST /v2/auth/sessions/revoke-others` | Bearer | — | `204` | `401` |
| `POST /v2/auth/realtime-token` | Bearer | — | `200 {token, expires_in}` (option A) | `401`, `403` |
| `POST /v2/auth/migrate` | Bearer **Supabase** JWT | `{device{…}}` | same as `/session` | `401` — transition only (§8) |
| `GET /.well-known/jwks.json` | none | — | public signing keys | — |
| `POST /v1/admin/accounts/{id}/sessions/revoke` | staff role | `{reason}` | `204` | `403` |

Rules: the server never accepts a user id from the client for identity; `sub`/`sid` come only from verified tokens. `/session` is idempotent per `Idempotency-Key` + token hash, so a retried request returns the same session instead of creating a second one.

---

## 4. PostgreSQL schema changes (all additive in phase 1)

```sql
-- Dashuri-owned phone identity (replaces reading auth.users.phone)
create table identity.phone_identities (
  user_id        uuid primary key references identity.accounts (id),
  phone_e164     text not null unique,          -- +91…
  firebase_uid   text unique,                   -- last Firebase uid seen
  verified_at    timestamptz not null,
  created_at     timestamptz not null default now()
);

create table identity.sessions (
  id              uuid primary key default gen_random_uuid(),
  user_id         uuid not null references identity.accounts (id),
  device_id       text not null,                -- app-generated UUID; labelling and limits only, never trusted for auth
  device_platform text not null check (device_platform in ('android','ios','web')),
  device_model    text,
  app_version     text,
  created_at      timestamptz not null default now(),
  last_used_at    timestamptz not null default now(),
  idle_expires_at timestamptz not null,
  expires_at      timestamptz not null,         -- absolute (60 days)
  revoked_at      timestamptz,
  revoked_reason  text check (revoked_reason in ('logout','user_revoked','refresh_reuse','admin','suspended','banned','superseded'))
);
create index on identity.sessions (user_id) where revoked_at is null;

create table identity.refresh_tokens (
  id          uuid primary key default gen_random_uuid(),
  session_id  uuid not null references identity.sessions (id),
  token_hash  bytea not null unique,           -- sha256
  parent_id   uuid references identity.refresh_tokens (id),
  issued_at   timestamptz not null default now(),
  used_at     timestamptz,                     -- set once, on rotation
  expires_at  timestamptz not null
);

create table identity.firebase_token_uses (     -- one-time exchange (Postgres fallback when Redis is off)
  token_hash  bytea primary key,
  firebase_uid text not null,
  expires_at  timestamptz not null             -- token exp; purged by the scheduled-jobs tick
);

create table identity.auth_events (             -- append-only audit
  id bigserial primary key, at timestamptz not null default now(),
  user_id uuid, session_id uuid, kind text not null,  -- sign_in, refresh, reuse_detected, revoke, migrate…
  ip_hash bytea, device_id text, detail jsonb
);
```

Same RLS pattern as every other table: RLS on, no grants to `anon`/`authenticated`, `api_service` only.

Phase 1 backfill: `phone_identities` from `auth.users` (id, phone) for existing accounts. Phase 4 (later, separate approval): change the three SQL functions to read `phone_identities`, then drop the FK to `auth.users`.

Refresh rotation in one transaction: `select … for update` the token by hash → if `used_at` is set → **reuse**: revoke the session, log `reuse_detected`, return 401 → else set `used_at`, insert the child token, bump `last_used_at`.

---

## 5. Redis key strategy

**Cost note first:** there is no Redis today. Google Memorystore is a paid always-on instance (**[to verify]** current price, roughly tens of dollars a month at minimum). The free option is Upstash Redis's free tier with a Mumbai region (**[to verify]** current limits). Per your cost rule I will not create either without your approval.

**Proposal:** build a `RateStore` / `LockStore` port with **two adapters**: Postgres (default, free, works today) and Redis (switched on by `REDIS_URL`). The same keys and tests cover both. Redis only ever holds counters and locks with TTLs; losing it degrades to the Postgres path and never grants access.

Keys (prefix `dsh:{env}:`; phone, IP and device are **HMAC-SHA256 with a server pepper**, never raw):

| Key | Type / TTL | Purpose | Limit (initial) |
|---|---|---|---|
| `rl:otp:phone:{h}:{yyyymmdd}` | counter / 26 h | SMS per number per IST day | 3 |
| `rl:otp:ip:{h}:{10min}` | counter / 10 min | SMS requests per IP | 10 |
| `rl:otp:device:{h}:{1h}` | counter / 1 h | SMS requests per device id | 5 |
| `rl:session:ip:{h}:{1min}` | counter / 1 min | exchange attempts per IP | 20 |
| `rl:session:fail:phone:{h}` | counter / 1 h | failed exchanges per number | 10 → temporary block |
| `blk:phone:{h}` | flag / 1 h | temporary authentication block | — |
| `once:fbtoken:{sha256}` | SET NX / until token `exp` | one-time Firebase ID token use | 1 |
| `rl:refresh:session:{sid}:{1min}` | counter / 1 min | refresh storms from a broken client | 10 |
| `lock:session:create:{phone h}` | SET NX / 10 s | serialise concurrent first sign-ins (no duplicate users or sessions) | — |

The daily SMS limit stays authoritative in Postgres (existing table). Redis is an accelerator for the burst limits.

---

## 6. Flutter migration requirements

1. **`GoSessionGateway`** replaces `SupabaseSessionGateway` behind the existing `SessionGateway` / `AccessTokenProvider` contracts. BLoCs and pages do not change.
2. **Token store**: refresh token in `flutter_secure_storage`; access token in memory; `watchSession()` driven by the store.
3. **`ApiClient`**: on 401 `token_expired`, run **one single-flight refresh**, then retry once. Concurrent requests wait on the same refresh, so there is never more than one rotation in flight (otherwise rotation would look like reuse).
4. **Device id**: a UUID generated once and kept in secure storage; sent on `/session` and `/allowance`.
5. **Firebase**: unchanged OTP flow; sign out of Firebase after the exchange; wire the unused auto-retrieved credential to auto-submit on Android (also faster sign-in).
6. **Realtime**: initialise Supabase with `accessToken: () => goRealtimeToken()` (option A) and stop using Supabase Auth in the app.
7. **Migration on first launch of the new build**: if a Supabase session exists and no Go session, call `/v2/auth/migrate` once, store the Go session, sign out of Supabase. Users are **not** asked to log in again (no SMS cost).
8. **Logout** calls `/v2/auth/logout`; a **"Devices" list** in Profile with "Sign out" per device (can follow in a later build).
9. **401 `session_revoked` / `refresh_reused`** → local sign-out, back to the login screen (the existing 401 → sign-out path).
10. **Web app and admin console**: same contracts in TypeScript. Admin console moves from Supabase OTP to Firebase → `/v2/auth/session` with staff roles checked by Go.

---

## 7. Security threat model

| Threat | Today | With this proposal |
|---|---|---|
| Forged Firebase token | Signature, iss, aud, exp checked | Same, via the Admin SDK; algorithm pinned |
| Replay of a captured Firebase ID token | **Possible for ~1 h** (new session each time) | One-time use + `auth_time` ≤ 5 min + revocation check |
| OTP brute force / code reuse | Firebase (verification id single-use, attempt limits) | Unchanged (Firebase); we add per-number failed-exchange counter and temporary block |
| SMS pumping / toll fraud | 3/day per number (client can skip the check) | + per-IP and per-device limits; recommend Firebase **SMS region policy = India only** and the "before SMS" blocking function **[to verify plan requirement]** |
| Stolen refresh token | Supabase rotation | Rotation + **reuse detection revokes the whole session**; secure storage; device list lets the user kill it |
| Stolen access token | Valid until expiry (Supabase default 1 h) | 15 min, and `sid` checked against the session table on every request |
| Client-supplied user id / IDOR | Not trusted (verified) | Not trusted; `sub` only from verified tokens |
| Suspended/banned user keeps acting | API blocked; Realtime + refresh still valid | API blocked; ban revokes all sessions; realtime token ≤ 15 min |
| Signing-key compromise | Supabase-managed | Key only in Secret Manager; `kid` rotation; revoke-all-sessions runbook |
| Service-account exposure | No service-account keys in the app | Same; ADC only, no key files anywhere |
| Duplicate accounts from concurrent first sign-ins | Handled by Supabase `phone_exists` retry | Unique `phone_e164` + per-phone lock + idempotency key |
| Recycled phone numbers / SIM swap | Not handled | Out of scope for v1. Noted: a new Firebase uid for a known number → log it, and later notify the old devices |
| Enumeration (is this number registered?) | Allowance answers the same for new and existing | Kept |
| Personal data in logs | Phone hashed in the allowance table | Phone/IP/device hashed in Redis and audit; no tokens logged |

---

## 8. Backward compatibility and migration strategy

- **Dual-stack middleware.** The API accepts **both** Supabase JWTs (current verifier) and Go JWTs (new verifier), chosen by `iss`/`kid`. Old builds (≤ 0.1.0+12) keep working untouched.
- **`/v1/auth/phone/session` stays** until the minimum supported app version is past the switch. Removing it is a later, separate step.
- **Server flag** `AUTH_V2_ENABLED` (off by default). New app build: if `/v2/auth/session` answers 404/503, it falls back to the v1 path, so the app can ship before the server switch.
- **Existing sessions** move silently via `/v2/auth/migrate` (§6.7).
- **User ids never change.** New users created by Go also get an `auth.users` row while the FK exists (one admin call, phase 1–3), so nothing that joins on it breaks.
- **Revocation during transition**: suspension/ban revokes Go sessions **and** calls Supabase admin sign-out for that user, covering both stacks.
- **Cleanup (phase 4, separate approval):** drop Supabase session issuance and the password-reset trick, move the SQL functions to `phone_identities`, drop the FK, remove the v1 endpoint and the Supabase JWT verifier.

---

## 9. Testing strategy (follows your QA policy)

You test **only** final acceptance on the two phones. Everything else is mine, and every report will label each test **automated / emulator / mocked / real device** and will never mark something passed that did not run.

| Layer | Tooling (available on this Mac **[verified]**) | Covers |
|---|---|---|
| Go unit | `go test` | Token minting/verification, rotation state machine, reuse detection, claim checks (expired, wrong aud/iss, alg none, bad sig, stale auth_time), limit maths |
| Go integration | Postgres via the existing `pgtest` harness (Docker available); **real Redis** via local `redis-server`; **Firebase Auth emulator** (`firebase` CLI + Java present) for real ID tokens incl. revoked users | Full `/v2/auth/*` flows, transactions and rollback, concurrent refresh (race test), duplicate `/session` requests, suspension and revocation, both store adapters |
| Contract | OpenAPI spec diffed against handlers (existing contract tests) | Endpoint shapes and error codes |
| Flutter unit / BLoC / widget | `flutter test`, `flutter analyze`, `dart format --set-exit-if-changed` | Gateway, token store, single-flight refresh, 401 handling, migration path, loading and error states |
| Android emulator E2E | `integration_test` on an Android emulator (**none exists yet — I'll create one locally, free**) against the **dev** backend + Firebase **test phone numbers** (fixed codes, no SMS) | Registration, login, OTP screen transitions, manual code entry, errors, persistence across restart, logout, suspension screen, airplane-mode recovery |
| Build verification | AAB build, version code, signature, manifest, `git diff` review, secret scan, check that `config/production.json` is the production one | Before any build is handed to you |

Your scenario table mapped:

| Scenario | Where it's tested |
|---|---|
| New number / existing account login | Go integration (emulator tokens) + Android emulator E2E |
| Incorrect / expired / reused OTP | **Firebase's responsibility** — tested via the Firebase emulator and test numbers that Firebase rejects them; our code's error mapping is unit-tested. Real SMS: device only |
| Multiple OTP requests → limited | Go integration (Redis and Postgres adapters) |
| Invalid / expired / revoked Firebase token | Go unit (signed test keys) + integration (emulator revoke) |
| Suspended account | Go integration + emulator E2E |
| Refresh rotation / reuse | Go unit + integration incl. concurrent race |
| Revoked session | Go integration + Flutter widget test |
| Network interruption | Flutter unit (fake client) + emulator E2E (airplane mode) |
| Duplicate requests | Go integration (parallel `/session` with the same key → one session) |

**Needs the real phones (and why):** real SMS delivery and timing; Android SMS auto-retrieval with a real carrier SMS; Play Integrity on a Play-installed build; the Play-signed build's API-key restriction. These go into one acceptance checklist at the end.

---

## 10. Deployment and rollback plan

| Phase | What | Where | Rollback |
|---|---|---|---|
| 0. Spikes (½–1 day) | Realtime option A on dev Supabase; Admin SDK revocation check with ADC on dev; Firebase emulator in tests | dev only | Nothing to roll back |
| 1. Backend | Schema (additive), `/v2/auth/*`, dual-stack middleware, both store adapters, full test suite | dev Cloud Run + dev DB | Flag off; v1 untouched |
| 2. Flutter | `GoSessionGateway`, token store, migration, realtime token, auto-submit OTP; emulator E2E | dev | Build falls back to v1 if v2 is unavailable |
| 3. Production (**each step needs your approval**) | a) migration on prod (additive) b) IAM role for the runtime SA c) signing key in Secret Manager d) deploy with flag **off** e) flag on f) Play internal build → your two-phone acceptance | prod | Flag off → instant return to v1 sessions; dual-stack middleware keeps both token types valid; schema is additive (no down-migration needed) |
| 4. Cleanup | Remove Supabase session issuance, FK, v1 endpoint, admin console switch | later, separate approval | Per step |

Estimated effort **[assumption]**: phase 0 ½–1 day; phase 1 2–3 days; phase 2 2 days; phase 3 ½ day plus your acceptance pass.

---

## Decisions I need from you

1. **Approve the proposal** (or change it) before any code is written.
2. **Redis:** start with the Postgres adapter (free), and add Upstash free tier or Memorystore (paid) later?
3. **Realtime:** run the option A spike on dev first? (Recommended.)
4. **Token lifetimes:** 15 min access / 60-day absolute / 30-day idle sessions?
5. **Admin console:** move it in this project, or keep Supabase OTP for staff until phase 4?

---

## 11. Phase 0 results (2 Dec 2026)

Founder decisions applied: Go-centric architecture approved in principle; **Postgres-backed limits first** (Redis-ready port); **Realtime option A spike approved**; tokens **15 min / 60 days absolute / 30 days idle**, rotation on every refresh, reuse detection, per-device and account-wide revocation; **admin console stays separate** (own security phase later). Nothing was deployed; production and the hosted dev project were not touched. Evidence and how to rerun: `spikes/auth-phase0/README.md`.

Every result below is labelled by where it ran. **Local** = local Supabase stack in Docker with all 29 repo migrations. **Emulator** = Firebase Auth emulator. **Prod-mode SDK** = Firebase Admin SDK against Google's real public keys (no emulator). Nothing here ran on a real device.

### 11.1 Supabase Realtime trusting a Go key — 21/21 passed (local)

Setup: the local stack trusts two ES256 keys — Supabase's own signing key and a **public-only** Go realtime key (Supabase never holds its private half).

| # | Test | Result |
|---|---|---|
| R01 | Go token, own `user:<id>` channel, existing UUID | joined + message delivered |
| R02 | Go token, someone else's `user:` channel | **denied by RLS** |
| R03/R04 | Go token, `call:<id>` as caller / receiver | joined + delivered |
| R05 | Go token, non-participant on `call:<id>` | **denied by RLS** |
| R06 | Token signed with an untrusted key | rejected (unknown kid) |
| R07 | Token signed with the Go **API** key (deliberately not trusted by Supabase) | rejected — API tokens cannot open Realtime |
| R08 | `alg: none` | rejected |
| R09 | Expired token | rejected |
| R10 | `role: anon` | denied |
| R11 | Supabase-issued-style token (today's app) | joined + delivered — **backward compatible** |
| R12 | Payload tampered after signing | rejected (signature) |
| R13 | Go-only user id with **no `auth.users` row** | joined + delivered — Realtime needs only the `sub` claim |
| R14/R15 | Token with an active / **revoked** session id (`sid`) checked in the RLS policy | joined / **denied** |
| R16 | Session revoked **after** joining | **still delivered** — RLS is evaluated at join, not per message |
| R17 | Token expires while subscribed | server sends "Token has expired", closes the channel; nothing delivered after |
| R18 | Client sends a fresh token before expiry | channel stays open, delivery continues |
| R19–R21 | Go realtime token against PostgREST (`identity`, `calls`, `public`) | no data (schemas not exposed / permission denied) |

Chat and call updates use exactly this path (Go publishes to `user:<id>` / `call:<id>` with `private: true` via `/realtime/v1/api/broadcast`); the spike sends the same request shape as `backend/internal/adapters/supabase/realtime.go`.

**Revocation behaviour (R16/R17):** revoking a session blocks new joins immediately, but an already-open channel keeps receiving until its realtime token expires. Therefore realtime tokens must be **short-lived (5 min proposed)** and refreshed by the app; a revoked or suspended user loses Realtime within ≤ 5 min. The RLS policy gains a `sid` check (R14/R15) so a revoked session cannot rejoin.

### 11.2 Security finding: a Supabase-trusted key is service-role-equivalent (local)

| # | Test | Result |
|---|---|---|
| R22 | Token signed with the trusted Go key claiming `role: service_role` → PostgREST | **200, rows returned (RLS bypassed)** |
| R23 | Same → Storage, list buckets | **200, private buckets listed** |
| R24 | `role: authenticated` → Storage | 200, empty list (no access) |

Any key Supabase trusts can sign `service_role` tokens. This is how Supabase works (its own key and legacy JWT secret behave the same). It is **not a new privilege level** — the Go API already holds three service-role-class secrets (Realtime, Storage and Auth admin keys) — but it is a new secret with that power. Required controls:

1. **Separate keys:** the API access-token key is never trusted by Supabase (R07); the realtime key signs only realtime tokens.
2. **Minting code** emits only `role: authenticated`, `aud: authenticated`, `sub`, `sid`, `exp ≤ 5 min`; unit tests assert it can never emit another role.
3. **Key custody:** preferably **Cloud KMS** (non-exportable EC P-256 key; Go calls KMS to sign; cost ≈ a few cents a month **[to verify]**), otherwise Secret Manager readable only by the API runtime service account.
4. **Supabase holds only the public half** — this worked locally. **Corrected 2 Dec (see §12.1):** on *hosted* Supabase, the JWT Signing Keys page needs the **private** key to import, and an imported key sits on *standby* and is **not trusted** until it is rotated in as Supabase Auth's own signing key. That route is therefore **rejected**. The hosted route is **Third-Party Auth → Custom OIDC**: Supabase fetches only our **public** keys from our issuer's JWKS URL. Nothing private ever leaves KMS.
5. Rotation runbook: add new key → switch minting → revoke old key in Supabase.

**Alternative if this is unacceptable:** option B — Go serves realtime itself (WebSocket/SSE relaying the user's channels); Supabase trusts no Go key at all. Costs more build time and Cloud Run instance time; recommended only if you reject the controls above.

### 11.3 Firebase Admin SDK — 10/10 passed (emulator + prod-mode SDK)

| # | Test | Where | Result |
|---|---|---|---|
| F01 | Phone sign-in → `VerifyIDTokenAndCheckRevoked` | emulator | ok; `phone_number`, `sign_in_provider=phone`, aud/iss correct |
| F02 | Wrong code | emulator | Firebase rejects (`INVALID_CODE`) |
| F03 | Same code used twice | emulator | Firebase rejects the second use (`INVALID_SESSION_INFO`) |
| F04 | Firebase refresh tokens revoked | emulator | `CheckRevoked` → revoked. (Production SDK's plain `VerifyIDToken` does **not** check revocation, so we must always call `…AndCheckRevoked`.) |
| F05 | Disabled Firebase user | emulator | rejected (`user has been disabled`) |
| F06 | Token from another Firebase project | emulator | rejected (aud mismatch) |
| F07 | 25 concurrent verify + exchange of one token | emulator + local DB | 25 verifications ok (stateless), **exactly 1 session**, 24 `token_already_used` |
| F08 | Unsigned emulator token in production mode | prod-mode SDK | rejected (no kid) |
| F09 | Forged RS256 token (unknown / empty kid) | prod-mode SDK | rejected (signature / kid) |
| F10 | Expired; wrong audience | prod-mode SDK | rejected |

Findings:

* **OTP replay / brute force is Firebase's job and it works** (F02, F03). We do not and cannot see the code; our protections apply to SMS sending (limits) and the ID-token exchange.
* **ID-token replay is ours to stop** — a valid Firebase ID token is a bearer token for ~1 h. One-time use + `auth_time ≤ 5 min` (P12, P15, F07).
* **Revocation check needs credentials.** `CheckRevoked` and disabled-user checks call Firebase with the API's identity: the runtime service account needs a Firebase Auth read role **[to verify exact role on dev]**. Plain signature verification needs no credentials (F08–F10 ran with none).
* Emulator caveat: emulator tokens are unsigned, so signature checks are proven only by F08–F10 (prod-mode SDK).

### 11.4 Sessions, limits, replay and retries — 15/15 passed (local Postgres + local Redis, `-race`)

| # | Test | Result |
|---|---|---|
| P01 | Postgres limiter, 200 concurrent hits, limit 10 | exactly 10 allowed |
| P02 | Redis limiter, same | exactly 10 allowed |
| P03 | Windows independent (both stores) | 4th hit blocked, next window allowed |
| P04 | Redis one-time claim, 100 concurrent | exactly 1 winner |
| P05 | Rotation chain ×5 | each refresh → new token, same session |
| P06 | Reuse of a rotated token | `refresh_reused`; whole session revoked, incl. the legitimate newer token |
| P07 | **20 parallel refreshes of the same token** | exactly 1 rotation; the rest reuse-detected → **session revoked** (see below) |
| P08 | Active user refreshing every 20 days | token never outlives day 60; refresh at day 60 → `session_expired` |
| P09 | Idle > 30 days | `session_expired` |
| P10 | Failure mid-rotation | transaction rolled back; token still usable |
| P11 | Revoke one device / revoke all | other device unaffected / all revoked; refresh on revoked → `session_revoked` |
| P12 | Exchange keeps **existing UUID**; replay with another idempotency key | session on the existing UUID; replay → `token_already_used` |
| P13 | Retry after a lost response (same idempotency key) | **same session returned** (sealed with AES-GCM for the retry window) |
| P14 | 30 concurrent duplicates, same key / different keys | 1 session both ways; same key → all get it; different keys → 29 rejected |
| P15 | `auth_time` 6 min old | `firebase_token_stale` |

**Design change from P07:** strict reuse detection punishes an honest app that fires two refreshes at once (resume + realtime + API call). Two layers:
1. App: single-flight refresh (one refresh in flight; others wait) — mandatory.
2. Server: a **10-second grace** for the token just rotated: the same old token presented again by the same session within 10 s gets the same sealed child back instead of a revocation (Supabase itself uses a 10 s reuse interval). After 10 s, reuse revokes the session.

### 11.5 UUIDs and user-owned data (local)

* Only `identity.accounts` references `auth.users`; **63 foreign keys in 49 tables** reference `identity.accounts` (wallets, ledger, chat, calls, hosting, moderation, payouts…). Keeping `identity.accounts.id` unchanged keeps every relationship intact; the migration never rewrites ids.
* Two user-id columns have no FK by design (`ledger.user_xp.user_id`, `calls.media_events.user_id`); both keep the same ids, so they are unaffected.
* R13 + P12: Realtime and the new sessions work for existing UUIDs and for future Go-created users without `auth.users` rows.

### 11.6 Network retries and concurrency (summary)

| Situation | Handling | Evidence |
|---|---|---|
| Exchange response lost, app retries | Same idempotency key → same session | P13 |
| Double-tap / parallel exchange | One session | P14, F07 |
| Attacker replays a captured ID token | `token_already_used` | P12, F07 |
| Parallel refreshes from one app | Single-flight in app + 10 s server grace | P07 (gap found) |
| Refresh response lost | Within 10 s: grace returns the same child; after: user signs in again | design (Phase 1 test) |
| Firebase send retried | New SMS; counts against the daily limit | existing behaviour |

### 11.7 QA readiness

| Need | Status |
|---|---|
| Isolated Postgres | ready (local Supabase stack with all migrations; existing `pgtest` harness) |
| Redis | ready (local `redis-server`) |
| Firebase emulator | ready |
| Android emulator | ready: `Pixel_9_API_35` (Android 15) boots headless in seconds and reaches the Firebase emulator and local Supabase |
| Flutter E2E harness | **built 2 Dec** (§12.6): `apps/mobile/integration_test/` + `tool/e2e/`, against hosted dev with Firebase test numbers |
| Existing auth regression | 4 backend packages pass on unchanged code |

### 11.8 Architectural blockers and unresolved risks

| # | Item | Severity | Needs |
|---|---|---|---|
| 1 | **Hosted Supabase behaviour unverified**: ~~public-only key import~~ → superseded: Custom OIDC third-party issuer (§12.1) | **Blocker for option A** | See §12.1 and §12.8: host a static issuer on dev (your approval), you add it in the dashboard, then I rerun R01–R18 + the `service_role` check against hosted dev |
| 2 | Trusted key is service-role-equivalent (R22/R23) | High, accepted only with §11.2 controls | Your decision: KMS (recommended) vs Secret Manager vs option B |
| 3 | Admin SDK revocation check needs a Firebase Auth read role for the runtime service account | Medium | **Done on dev 2 Dec** (§12.5): custom role with `firebaseauth.users.get` only; prod later (your approval) |
| 4 | Concurrent refresh revokes sessions without grace/single-flight (P07) | Medium | Design change accepted into Phase 1 |
| 5 | Open channels survive revocation until token expiry (R16) | Medium | 5-min realtime tokens; `sid` check in RLS |
| 6 | Allowance check can be skipped by a modified client (SMS cost) | Medium | Firebase SMS region policy (India only) + per-IP/device limits; "before SMS" blocking function needs a plan check |
| 7 | Admin console remains on Supabase OTP | Accepted (your Decision 5) | Separate security phase |
| 8 | Cloud KMS is a new (very low-cost) paid resource | Low | Your approval if KMS is chosen |

Nothing found prevents the approach. Item 1 is the only gate before the migration can start.

---

## 12. Phase 0 follow-up evidence (2 Dec 2026, items 1–7)

Constraints kept: **no production change, no migration, no deploy, nothing committed, no paid resource created, no real customer account used.** Changes made on **hosted dev only** are listed in §12.9 with how to undo each one.

Labels: **local** (Docker Supabase + local Redis, `-race`), **emulator** (Firebase Auth emulator), **hosted dev** (real `dashuri-dev` Google APIs / dev Supabase / dev Cloud Run), **Android emulator** (real app build on `Pixel_9_API_35`), **real device** (none in this round).

### 12.1 Hosted Supabase: corrected route (item 1)

**What changed since §11.2:** Supabase's hosted docs show the *JWT Signing Keys* page cannot do what we need.
- Importing a key there requires the **private** key.
- An imported key starts on **standby** and is **not trusted**. Only the *current* key is trusted, and making ours current means Supabase Auth itself would sign with it.

So that route both exposes the private key and takes over Supabase Auth. **Rejected.**

**Correct route: Third-Party Auth → Custom OIDC** (dashboard only; not available in the CLI or `config.toml`).
- Supabase is given an **issuer URL**. It reads `<issuer>/.well-known/openid-configuration`, follows `jwks_uri`, and trusts tokens signed by the **public keys** listed there.
- **Only public keys are involved.** The private key stays in Cloud KMS and is never uploaded anywhere. No production project or setting is involved: you do this on `aesecwotyjtmmrexogiy` (dev) only.
- Token requirements: header `kid` matching a JWKS key; claim `iss` = the issuer URL exactly; `role` claim. The issuer must be **HTTPS**.
- Key changes in the JWKS are picked up within about 30 minutes, so rotation must publish a new key ≥ 30 min before signing with it (§12.2).
- Cost: third-party MAU are billed at $0.00325 above a **50,000 MAU quota included on the Free plan**. Dashuri is far below this, so **₹0 expected**.

**Prerequisite — needs your approval (it is a dev deploy):** a static HTTPS issuer on dev, serving two public files:
- `/.well-known/openid-configuration` — `{"issuer": "<url>", "jwks_uri": "<url>/jwks.json", "id_token_signing_alg_values_supported": ["ES256"], …}`
- `/jwks.json` — the realtime public key(s)

Proposed host: a **Firebase Hosting site on `dashuri-dev`**, e.g. `https://dashuri-dev-auth.web.app`. It costs nothing on the free hosting allowance and is not production. A public GCS bucket works too, at a few paise a month.

**Dashboard steps for you (after the issuer exists; about 5 minutes):**
1. Open the **dev** project (`aesecwotyjtmmrexogiy`). Check the project name in the header first. **Not** `qrexseposyzqzjpyxslv` (production).
2. **Authentication → Sign In / Providers → Third-Party Auth → Add provider → Custom OIDC** (shown on some plans as "Add connection").
3. **Issuer URL:** the exact URL I give you (no trailing slash). Leave any client-id/audience field as I specify. Paste nothing secret: there is nothing secret in this step.
4. Save, then tell me. I then run R01–R18 plus the new checks in §12.8 against hosted dev.
5. Undo at any time: delete the provider on the same page.

Also proposed for dev (SQL; your approval): a **restrictive** RLS policy on `realtime.messages` that accepts third-party tokens only when `auth.jwt()->>'iss'` is our realtime issuer **and** the `sid` is live. Supabase recommends this kind of policy, and it narrows what a third-party token can do even if another issuer is ever added.

**Still unverified on hosted (cannot be tested until the issuer exists):** whether hosted Supabase honours `role: service_role` from a third-party token. Locally a trusted key could (R22/R23). The signer can never mint it (§12.3), but I will test the hosted behaviour directly with a dev-only rogue key. If hosted honours it, KMS custody plus the guarded signer remain the controls. If hosted ignores it, the risk drops to "can act as any `authenticated` user", which the same controls cover.

### 12.2 Google Cloud KMS: cost, IAM, rotation, failure (item 2)

Nothing was created. Prices come from the official Cloud Billing catalog (Cloud KMS service, asia regions), read on 2 Dec 2026:

| Item | SOFTWARE protection (recommended) | HSM |
|---|---|---|
| Active asymmetric key version | **$0.06 / month** | ECDSA P-256: $2.50 / month (first 2,000), then $1.00 |
| Signing operation | **$0.000003** ($0.03 per 10,000) | $0.000015 ($0.15 per 10,000) |
| Free tier | none (the KMS free tier applies only to Autokey keys) | none |
| Key creation / public-key reads | no separate charge for creation; `GetPublicKey` is fetched once at start-up and cached **[minor; counted as an operation in the estimate]** | same |

Two keys: a **realtime** key (5-min tokens for Supabase) and an **API access-token** key (15-min tokens for Go). Usage model **[assumption]**: each active user is online about 1 h/day, giving 12 realtime + 4 access tokens per hour, so about 16 signatures per user per day. Grace/retry re-issues are not counted.

| Daily active users | Signatures / month | SOFTWARE / month | HSM / month |
|---|---|---|---|
| 100 | 48,000 | $0.12 + $0.01 = **≈ $0.13 (₹11)** | $5.00 + $0.72 = $5.72 |
| 1,000 | 480,000 | $0.12 + $1.44 = **≈ $1.56 (₹130)** | $5.00 + $7.20 = $12.20 |
| 10,000 | 4.8 M | $0.12 + $14.40 = **≈ $14.52 (₹1,210)** | $5.00 + $72.00 = $77.00 |

In each column the first figure is 2 key versions and the second is the signatures. During a rotation overlap the key cost briefly doubles (4 versions), adding $0.12 per month at most.

Recommendation: **SOFTWARE** protection. The key is still generated and held inside KMS and is **non-exportable**. KMS offers no export API for asymmetric keys at either level. HSM adds FIPS 140-2 Level 3 hardware, which we do not need at this stage. **Creating the key ring and keys is a paid resource: I will not create them without your yes.**

**IAM (least privilege):**
- Runtime service account (dev: a dedicated `dashuri-api` runtime SA instead of today's default compute SA):
  - `roles/cloudkms.signer` **on the two keys only**. Note: `signerVerifier` is not needed, because verification happens in Go with the cached public key.
  - `roles/cloudkms.publicKeyViewer` on the same keys.
- No one gets `cloudkms.cryptoKeyVersions.destroy` day to day. Key admin (`roles/cloudkms.admin`) is held only by you, on the key ring.
- Turn on **Data Access audit logs** for Cloud KMS so every `AsymmetricSign` is logged by Google as well as by our `signing_audit` table.

**Rotation (planned, about every 90 days, or immediately if compromise is suspected):**
1. Create a new key version (v2) and add its public key to the JWKS next to v1.
2. **Wait ≥ 30 min** (Supabase JWKS cache) and ≥ 15 min (API verifier cache).
3. Switch signing to v2 (config flag, no deploy needed if read from config).
4. Keep v1 in the JWKS until every v1 token has expired (5 min realtime, 15 min access), plus a margin. Then remove it from the JWKS and **disable** v1.
5. Schedule v1 for destruction only after 30 days. KMS keeps a destroyed version recoverable for the configured destroy-scheduled duration (default 30 days).

**Failure and recovery:**

| Failure | Effect | Handling |
|---|---|---|
| KMS slow or unavailable | No new realtime/access tokens; existing tokens keep working until they expire | Short timeout (2 s) and 2 retries with jitter. **Fail closed**: never fall back to a local key. App keeps its current token and retries; alert on error rate |
| Regional outage (asia-south1) | Same as above | Key ring in `asia-south1`, next to Cloud Run. A multi-region key is possible later but costs the same per version and adds latency |
| Quota exceeded | Signing errors | Default KMS crypto quotas are far above our rate **[to verify exact asymmetric-sign quota on the project]**. Alert at 50% |
| Response tampered or corrupted | Wrong signature | CRC32C integrity checks on request and response (implemented in `kms_signer.go`) |
| Key version disabled or destroyed by mistake | Signing fails | Destroy needs admin. A 30-day destroy-scheduled window allows restore; runbook: re-enable, or rotate to a new version |
| Suspected misuse of the runtime SA | Attacker could mint `authenticated` tokens (never `service_role`: the guard is in our code, and the restrictive RLS policy checks `iss`/`sid`) | Remove the SA's signer role, rotate the key, revoke all sessions. KMS + `signing_audit` logs show what was signed |

Latency **[assumption, to measure in Phase 1]**: a KMS sign from Cloud Run in the same region is typically a few tens of ms. Realtime tokens are issued every 5 min per user, not per request, so this is off the hot path.

### 12.3 Signing security (item 3) — 10/10 passed (local, `-race`)

Design (`spikes/auth-phase0/go/signer.go`):
- There is **no generic signing function or endpoint**. Each token kind has one constructor that builds the whole claim set from a server-verified `Principal` (user id, session id, account status, session live). Callers cannot pass claims.
- A final guard re-parses the payload before signing. It refuses anything that is not exactly the 8 fixed claims with `role = "authenticated"`, the fixed `aud`/`iss`, and a lifetime ≤ 5 min.
- Realtime tokens and API access tokens use **different keys, issuers and audiences**.
- Every issuance and every refusal is written to an **append-only** `signing_audit` table: update and delete are blocked by a trigger.
- The signer interface only ever receives a SHA-256 digest. With KMS the private key never exists outside KMS.

| # | Test | Result |
|---|---|---|
| S01 | Realtime token carries exactly the fixed claims, `role=authenticated` | pass |
| S02 | Guard rejects `service_role`, `anon`, `postgres`, `supabase_admin`, `Authenticated` (case) and empty role | pass — all refused before signing |
| S03 | Extra claim (`app_metadata.role=admin`), `aud=service_role`, foreign `iss`, long lifetime, missing `sid` | pass — refused |
| S04 | Suspended, banned or revoked-session principals | pass — no token, refusal audited |
| S05 | Realtime token used as API token and vice versa | pass — rejected both ways |
| S06 | HTTP body tries to choose `role`/`sub` (privilege escalation) | pass — ignored; token is for the authenticated caller with `authenticated` only |
| S07 | Forged, same-`kid` other key, `alg:none`, realtime-as-auth tokens to the HTTP endpoint | pass — 401 |
| S08 | Audit rows for issued and refused; `UPDATE`/`DELETE` on audit | pass — rows present; mutation rejected |
| S09 | Signer failure | pass — nothing issued (fails closed) |
| S10 | Malformed DER from the signer | pass — rejected |

The KMS adapter (`kms_signer.go`) compiles and shares the DER format tested above, but **has not run against a live KMS key** (none created).

### 12.4 Refresh concurrency (item 4) — 10/10 passed (local Postgres, `-race`)

Rules:
- Every refresh rotates.
- A token already used, presented again **by the same device within 10 s**, returns the **newest** token of the session instead of revoking. This covers lost responses and parallel requests.
- Reuse after 10 s, or from a different device, revokes the whole session.
- No refresh can move the session past its 60-day absolute expiry, because the idle expiry is capped at the absolute one.

| # | Scenario | Result |
|---|---|---|
| C01 | 2 simultaneous refreshes, same token | both get the **same** new token; session alive |
| C02 | 20 simultaneous refreshes | all 20 get the same new token; session alive |
| C03 | Response lost, app retries 2 s later | gets the token it missed; that token works |
| C04 | Duplicate requests (double tap / proxy retry) | same token; no revocation |
| C05 | Delayed duplicate after the child was already rotated again | gets the **newest** token (not a stale one); session alive |
| C06 | Retry at 11 s (outside the window) | treated as reuse → **session revoked** |
| C07 | Same token from another device within 10 s | **revoked** (no grace across devices) |
| C08 | Unused token presented by another device | **revoked** (theft) |
| C09 | Refresh on a revoked session (×5) | always `session_revoked`; nothing issued |
| C10 | Parallel burst after the grace window | single outcome, session revoked, no token leaked |

**Legitimate retries no longer terminate sessions** (C01–C05). This fixes the P07 gap from §11.4. The app's single-flight refresh remains required.

Known limit: the grace window returns a sealed copy of the token for 10 s. An attacker who has the old token **and** the device id **and** replays within 10 s gets the same token as the app. Both then share the session until either refreshes again, which triggers reuse detection. Accepted. Supabase's own refresh has the same 10 s reuse interval (observed on hosted dev in §12.6).

### 12.5 Firebase least-privilege IAM and revocation (item 5) — hosted dev

Done on `dashuri-dev` only:
- Custom role `projects/dashuri-dev/roles/firebaseAuthUserReader` with exactly one permission, `firebaseauth.users.get`.
- New service account `dashuri-auth-verifier@dashuri-dev.iam.gserviceaccount.com`, granted only that role.
- You (`ifbkelse@gmail.com`) hold `iam.serviceAccountTokenCreator` on that one SA so the test can act as it.
- **The dev Cloud Run service was not changed.** It still runs as the default compute SA. Switching it is a deploy: proposed for Phase 1.

| # | Test (real Google APIs, real Google-signed ID tokens for throwaway users) | Result |
|---|---|---|
| DEV01 | SA **without** the role calls `GetUser` (needed for revocation check) | `INSUFFICIENT_PERMISSION` — revocation check impossible without the role |
| DEV02a | Fresh real dev ID token → `VerifyIDTokenAndCheckRevoked` as the SA (`users.get` only) | **accepted**; uid, `aud=dashuri-dev`, `iss=securetoken.google.com/dashuri-dev` |
| DEV02b | SA tries to revoke tokens / disable a user | **denied** — the role is read-only |
| DEV02c | Admin revokes the user's tokens → `…AndCheckRevoked` | **rejected as revoked** |
| DEV02d | Same token → plain `VerifyIDToken` | **accepted** — production SDK does *not* check revocation by itself. Go must always call `…AndCheckRevoked` (code-review rule + test in Phase 1) |
| DEV02e | Disabled user's token → `…AndCheckRevoked` | **rejected (user disabled)** |
| — | Cleanup | both throwaway Firebase users deleted (HTTP 200) |

Test users were made with custom tokens (no phone number, no SMS). Evidence: `spikes/auth-phase0/results/dev-iam-{before,after}.txt`.

Plus, from §11.3 (emulator / prod-mode SDK): F01–F10 rerun 2 Dec, all pass.

### 12.6 Flutter automated QA (item 6) — Android emulator against hosted dev

Harness (new, uncommitted):
- `apps/mobile/integration_test/auth_e2e_test.dart`
- `apps/mobile/test_driver/integration_test.dart`
- `apps/mobile/tool/e2e/run_auth_e2e.sh` (runner)
- `tool/e2e/host_helper.py` (scenario switch; cuts the emulator's network with adb; refuses non-emulator serials)
- `tool/e2e/reset_e2e_user.sql` (deletes only the E2E test number's account and refuses if it owns anything else)
- `integration_test` + test-only `supabase_flutter` dev dependencies

How it runs:
- The **real app** (debug build) runs on `Pixel_9_API_35` against **hosted dev**: dev Cloud Run `dashuri-api` 00048, dev Supabase, dev Firebase.
- It uses **Firebase test phone numbers**, so no SMS is ever sent:
  - `+91 99999 99999`: existing dev test account, used for login only, never deleted.
  - `+91 99999 00001` / `00002`: added 2 Dec for E2E registration. Each has the server's 3-sends-per-day limit, so the runner picks a number per run (`register:9999900002`).
- Firebase app verification is switched off **in the test only** (allowed only for test numbers).
- One build serves every scenario. The app is force-stopped between scenarios (a real process restart) and its data is kept.

**Final run: 12/12 scenarios passed** in one sequence from a clean install (Android emulator, hosted dev; evidence `spikes/auth-phase0/results/android-e2e.txt`). The runner fails a scenario unless its body ran, reached its `PASS` line, and logged no framework exception.

| # | Scenario | Result |
|---|---|---|
| A01 | `sms_limit` — 4th code request of the day for one number | **refused** with "This number has used today's sign-in codes. Please try again tomorrow."; no code screen |
| A02 | `register` — new number → code → age gate → profile → rules → permissions → experience → Discover | **pass**; new dev account created. Send code → code screen 3.7 s; Verify → next screen 0.8 s (test number, no SMS) |
| A03 | `persist_signed_in` — force-stop and relaunch | **pass**: straight to Discover, no sign-in |
| A04 | `refresh` — Supabase session refresh in the running app | **pass**: new access + refresh token, same user; API calls (Profile) work after. INFO: hosted Supabase accepted the old refresh token immediately after rotation (its reuse interval) |
| A05 | `logout` — Profile → Settings → Log out | **pass**: Welcome screen, local session cleared, old refresh token **rejected by the server** ("Refresh Token Not Found") |
| A06 | `persist_signed_out` — relaunch after logout | **pass**: stays on Welcome |
| A07 | `wrong_otp` — existing account, wrong code, then right code | **pass**: wrong code rejected, no session; right code → Discover |
| A08 | `network_send` — network cut (adb, Wi-Fi + data off) before Send code | **pass**: "You seem to be offline…" on the phone step, no hang. After the network returned, the first 2 retries still said offline and the 3rd reached the code screen; then sign-in completed. **[Not concluded: likely the emulator's Wi-Fi reconnect time; recheck on a phone]** |
| A09 | `login` — existing account | **pass**: Send code 3.8 s; reaches Discover |
| A10–A12 | `logout` after each signed-in scenario | **pass** each time |

Earlier runs on the same day (not repeated in the final run):

| # | Scenario | Result |
|---|---|---|
| A13 | `suspended` — E2E account set to `suspended` in the dev DB, app relaunched | **FAIL on hosted dev**: the app opened Discover ("Couldn't load hosts") instead of the account-status screen. **Cause:** dev Cloud Run 00048 (built 1 Dec 22:19 IST) predates `a6882cd` (2 Dec), which makes `/v1/me` report the suspension. Not an auth-design issue; needs a dev redeploy (your approval), then rerun |
| A14 | `unsuspended` — status back to `active`, relaunch | **pass**: Discover |

**App findings from the E2E work (not fixed; this round is evidence only):**
1. `DiscoveryCubit.load` emits after the cubit is closed when Discover is disposed mid-load. Seen as a late "Cannot emit new states after calling close" in 5 scenarios. In the app it is logged, not a crash. Small fix, separate change.
2. Android 13+ notification-permission prompt appears on the first launch after sign-in and blocks the screen until answered. The runner pre-grants it on the emulator. Expected behaviour; noted for the phone checklist.

Bugs found **in the harness** and fixed while building it, kept here so the numbers can be trusted:
- A test declared after an `await` made `flutter drive` report "All tests passed" with **zero tests run**. Fixed, and the runner now requires a `PASS` line.
- `flutter drive` uninstalled the app (and its stored session) after each run. Fixed with `--keep-app-running` plus a force-stop.
- The app auto-submits the 6th digit, which raced the test's Verify tap. Fixed.

**Not automatable on the emulator — needs the two phones:**
- real SMS delivery and its timing
- SMS auto-retrieval / auto-fill with a carrier SMS
- Play Integrity / reCAPTCHA app verification (switched off for test numbers)
- the Play-signed build's API-key restriction
- push notifications on a real device
- mobile data ↔ Wi-Fi handover
- sign-in on two physical devices at once

### 12.7 Updated threat model (changes to §7)

| Threat | Control now proposed | Evidence |
|---|---|---|
| Realtime key misused to mint `service_role` | **Confirmed possible on hosted (H14–H16, H22).** RLS and `iss` cannot stop it (H11). Only barrier: no generic signer, guard allows only `authenticated`, key non-exportable in KMS, one SA with sign rights, audit table + KMS audit logs — or option B | S01–S03, S06, S08; R22–R24; H11, H14–H16, H22 |
| Private key leaks via Supabase | Supabase gets only the public JWKS (Custom OIDC); JWT Signing Keys import route rejected | §12.1 |
| Runtime SA compromised | Can mint `authenticated` tokens only, for 5 min each; signer role on two keys only; revoke role + rotate key + revoke-all runbook | §12.2 |
| Suspended / banned user | No realtime or access tokens issued; open channels close within 5 min | S04, R16/R17 |
| Honest parallel refresh / lost response | Same-device 10 s grace returns newest token | C01–C05 |
| Stolen refresh token used elsewhere | Device-bound; cross-device use revokes the session | C07, C08 |
| Session lives forever via refresh | Idle expiry capped at absolute 60 days | P08 |
| Revoked / disabled Firebase user | `VerifyIDTokenAndCheckRevoked` with read-only role | DEV02c, DEV02e |
| Verifier SA over-privileged | Custom role, `users.get` only; write attempts denied | DEV01, DEV02b |
| JWKS cache delays rotation | Publish new key ≥ 30 min before use; keep old until tokens expire | §12.2 |
| **New:** dev/prod drift hides fixes | E2E caught dev Cloud Run running code older than `main` (§12.6 suspension) | §12.6 |

All other rows of §7 are unchanged.

### 12.8 Remaining risks and blockers before Phase 1

| # | Item | Severity | Needs |
|---|---|---|---|
| 1 | **Answered 2 Dec (§12.11): hosted Supabase honours `service_role` / `postgres` in a third-party token.** Option A rejected; trust removed (§12.12) | **Decision needed** | Choose among the alternatives in §13 (recommended: B now, C next) |
| 2 | KMS keys not created; KMS adapter not run live | Medium | Your yes to create a SOFTWARE key ring + 2 keys on **dev** (≈ $0.12/month + pennies of signing) |
| 3 | Suspension E2E fails on hosted dev because dev runs code older than `main` (A13) | Medium (dev only) | A dev redeploy of current `main` (your approval); then rerun `suspended` |
| 3b | `DiscoveryCubit` emit-after-close (A-finding 1) | Low | Small separate fix |
| 4 | Dev Cloud Run still runs as the default compute SA (broad) | Medium | Phase 1: dedicated runtime SA with only the roles above |
| 5 | Grace window lets a same-device attacker share a session for ≤ 10 s | Low, accepted | — |
| 6 | Allowance check skippable by a modified client (SMS cost) | Medium | Firebase SMS region policy (India only) + per-IP/device limits (Phase 1) |
| 7 | Admin console stays on Supabase OTP | Accepted (Decision 5) | Separate phase |

### 12.9 Changes made on hosted dev (all reversible)

| Change | Undo |
|---|---|
| Custom role `firebaseAuthUserReader` (`firebaseauth.users.get`) | `gcloud iam roles delete firebaseAuthUserReader --project dashuri-dev` |
| SA `dashuri-auth-verifier` + its project binding to that role | `gcloud iam service-accounts delete dashuri-auth-verifier@dashuri-dev.iam.gserviceaccount.com` |
| Your `serviceAccountTokenCreator` on that SA | removed with the SA |
| Firebase test phone numbers `+91 99999 00001` and `+91 99999 00002` (fixed code; never texted) | Firebase console → Authentication → Sign-in method → Phone → remove |
| E2E accounts for those numbers in dev Supabase (created and deleted per run) | `tool/e2e/reset_e2e_user.sql` |
| Temporary `status='suspended'` on the E2E account (restored to `active`) | already restored |
| Throwaway Firebase users for DEV02 | deleted by the test |
| Firebase Hosting site `dashuri-dev-auth` — now serves an **empty** key set | `firebase hosting:sites:delete dashuri-dev-auth --project dashuri-dev` |
| Custom OIDC provider on dev Supabase | **deleted by you 2 Dec**; trust removal verified (§12.12) |

Also: one impersonated access token for the verifier SA was printed into this session's tool output by a diagnostic command. At that moment the SA had **no roles at all**, and the token expires after 1 hour. No action is needed. The scripts no longer print tokens.

### 12.10 QA report (this milestone)

| Suite | Kind | Ran | Passed | Notes |
|---|---|---|---|---|
| Go spike: F01–F10, P01–P15 (P07 replaced by C-series), C01–C10, S01–S10 | automated, local + emulator, `-race` | 44 | **44** | rerun 2 Dec; `results/go-tests.txt` |
| Go spike: DEV01, DEV02 (5 checks) | automated, **hosted dev** real Google APIs | 2 | **2** | `results/dev-iam-{before,after}.txt` |
| Realtime R01–R24 + key scope | automated, local | 24 | 24 | from §11 (not rerun) |
| Hosted Realtime + privilege H01–H28 | automated, **hosted dev** (Custom OIDC) | 28 | 24 as designed; **4 security failures** (H11, H14–H16) | §12.11; `results/hosted_realtime.{txt,json}`, `results/hosted_postgrest.txt` |
| Android emulator auth E2E (final run) | emulator, real app, hosted dev, Firebase test numbers | 12 | **12** | `results/android-e2e.txt` |
| Android emulator: suspension (A13/A14) | emulator, hosted dev | 2 | 1 | A13 fails because dev Cloud Run predates `a6882cd` |
| App unit/widget tests (`apps/mobile`) after adding dev dependencies | automated | 63 | **63** | `flutter analyze`: no issues |
| Real device | — | **0** | — | nothing in this round ran on a phone |

**Not verified:** real SMS delivery (none sent), live KMS signing (no key created), `sid` revocation in RLS on hosted (R14–R16 need a dev table + policy change — not approved), today's Supabase-issued token on hosted Realtime (the app uses it daily on dev, but no scripted test).

**Build status:** no app build was made for the phones. **Ready for devices: no** — there is no new behaviour for the phones to test. Nothing is committed or deployed.


### 12.11 Hosted dev results: Realtime and privileges with a Custom OIDC issuer (2 Dec 2026, after your approval)

Setup:
- **Issuer:** `https://dashuri-dev-auth.web.app` on Firebase Hosting, project `dashuri-dev`. It serves only `/.well-known/openid-configuration` and `/jwks.json`, which holds one public P-256 key, `kid aec5cbc6…`. All other paths return 404.
- **Private half:** stays in the git-ignored `spikes/auth-phase0/keys/hosted_dev_realtime.json`. This is a disposable test key, not KMS.
- **Supabase:** you added it on dev (`aesecwotyjtmmrexogiy`) under Third-Party Auth → Custom OIDC.
- **Test data:** existing dev test accounts A (caller), B (receiver) and C (non-participant), plus one past call between A and B. All read-only.
- **Messages:** sent with `realtime.send()`, the backend's own path. Event `spike_test`, with a marker payload.
- **Run:** `spikes/auth-phase0/hosted_realtime.mjs`, `hosted_postgrest_probe.mjs`.

**Channel restrictions with role `authenticated` (existing RLS): all as designed.**

| # | Test | Result |
|---|---|---|
| H01 | Own `user:` channel | joined + delivered |
| H02 | Someone else's `user:` channel | **denied** ("no permission to read") |
| H03 / H04 | `call:` channel as caller / receiver | joined + delivered |
| H05 | `call:` channel as non-participant | **denied** |
| H12 | `role: anon` | **denied** |
| H13 | Go-only user id with no `auth.users` row, own channel | joined + delivered |
| H21 | Storage bucket list as `authenticated` | 200, **0 buckets** (private buckets hidden) |

**Token validation: as designed.**

| # | Test | Result |
|---|---|---|
| H06 | Key not in our JWKS | rejected (unknown kid) |
| H07 | Rogue key **reusing our kid** | rejected (signature) |
| H08 | `alg: none` | rejected |
| H09 | Expired | rejected |
| H10 | Payload tampered after signing | rejected (signature) |
| H17 | Token expires while subscribed, no refresh | server sent "Token has expired", nothing delivered after |
| H18 | Fresh token sent before expiry | channel stayed open, message delivered |
| H23 | Auth admin API (`/auth/v1/admin/users`) with a `service_role` third-party token | **403** — Supabase Auth does not trust third-party keys |

**Security failures: confirmed on hosted.**

| # | Test | Result |
|---|---|---|
| H14 | Our trusted key, `role: service_role`, `user:<B>` channel | **joined + received B's message** (RLS bypassed) |
| H15 | `role: service_role`, call channel as non-participant | **joined + received** |
| H16 | `role: postgres`, `user:<B>` | **joined + received** |
| H22 | Storage bucket list with `role: service_role` | **200, all 4 private buckets listed** (Storage admin) |
| H26 | Data API with `role: service_role` | token **accepted**. On dev only the empty `public` schema is exposed, so no data came back; `identity`, `storage` → "Invalid schema" (H24/H25/H27/H28) |
| H11 | Our trusted key with a **foreign `iss`** | **accepted** — Realtime selects the key by `kid` and does not check `iss` |

**What this means:**
1. **Hosted behaves like the local spike (R22/R23).** Anyone who can sign with a key Supabase trusts can act as `service_role` on Realtime and Storage. This is not a misconfiguration we can turn off: Supabase applies the token's `role` claim, as its docs describe.
2. **RLS cannot contain it.** `service_role`/`postgres` bypass RLS, so the restrictive `iss`/`sid` policy proposed in §12.1 only narrows `authenticated` tokens. It does not stop a forged `service_role` token. H11 also shows `iss` gives no protection at the Realtime layer.
3. **The only barrier is the signing key and the signer.**
   - The key is non-exportable in KMS.
   - The guarded signer can never mint another role (S01–S03, S06).
   - KMS access is limited to one runtime service account.
   - Every signature is audited (our table and KMS audit logs).

   This is the **same risk class** as the Supabase service keys the Go API already holds today, but it adds one more such secret.
4. **Auth admin and the Data API's private schemas stay out of reach** (H23–H28). The exposure is **Realtime (all channels) and Storage (all buckets/files)**.

**Decision for you before Phase 1:**
- **Option A + controls (recommended if you accept the risk class above).** Custom OIDC trust; realtime key in KMS (SOFTWARE, about $0.06/month per key + signing); guarded signer; dedicated runtime SA; alerts on KMS sign volume; keep using `realtime.send` from Go. Short realtime tokens (5 min) and refresh are already proven on hosted (H17/H18).
- **Option B (zero trust).** Supabase trusts no Go key. The app keeps a Supabase-issued session only for Realtime, or Go relays realtime over its own WebSocket. B removes the service-role-equivalent key entirely, but costs more build time (and Cloud Run instance time if Go relays).

**Dev state after the tests (nothing else changed):**
- The Custom OIDC provider is **still enabled** on dev.
- While it is enabled, whoever holds `keys/hosted_dev_realtime.json` (only this Mac) can act as `service_role` on dev Realtime/Storage.
- Recommended now: **remove the provider** (Authentication → Sign In / Providers → Third-Party Auth → delete), or let me replace the published JWKS with an empty key set. Either needs your OK.
- The issuer site itself is harmless without the provider.
- 5 test broadcasts were sent to the channels of dev test accounts A and B, the test call, and the non-existent user. They are not stored in any table the app reads.

### 12.12 Security report: Custom OIDC trust removed (2 Dec 2026, your instruction)

**Findings (hosted dev, §12.11):**
1. A token signed by a Supabase-trusted third-party key with `role: service_role` **bypasses Realtime RLS** and receives any user's and any call's channel (H14, H15).
2. `role: postgres` tokens also reach unauthorized channels (H16).
3. `service_role` tokens get **Storage admin**: every private bucket is listed (H22).
4. Realtime **does not enforce the issuer**. A trusted key with a foreign `iss` is accepted (H11), so no `iss` policy can contain it.
5. The Data API accepted the `service_role` token (H26). On dev it exposes only the empty `public` schema, so no data was reachable.
6. Supabase Auth's admin API rejected third-party tokens (H23).

**Removal and verification:**

| Step | Done | Evidence |
|---|---|---|
| Published key set emptied (`/jwks.json` → `{"keys": []}`) | 22:02 IST | First recheck right after: Supabase's cached copy still trusted the key (`service_role` still listed 4 buckets) — cache, as expected |
| Custom OIDC provider deleted on dev (`aesecwotyjtmmrexogiy`) | by you | — |
| Three test tokens signed **before** removal (`authenticated`, `service_role`, `postgres`; valid 4 h) re-tried on Realtime + Storage | after deletion | **all rejected** on both: Realtime `JwtSignerError … kid aec5cbc6…`; Storage 400 (no key) — `results/trust_removal.txt` |
| Local test keys (`hosted_dev_realtime`, `hosted_dev_rogue`) and the saved tokens retired | after verification | Overwritten with random bytes, then deleted. A search of the repo, scratchpads and session logs for the private values found **no copy**. They were never committed (`keys/` is git-ignored) and never printed. Caveat: on an SSD, overwriting cannot guarantee that no physical copy remains; the key is now trusted nowhere, so this is moot |
| Normal dev sign-in after removal (Android emulator, hosted dev) | after removal | **5/5:** login, restart persistence, refresh, logout (server revokes the refresh token), signed-out restart — `results/post_removal_e2e.txt` |
| Production | not touched | — |

**Still in place (harmless, your call):**
- The Firebase Hosting site `dashuri-dev-auth` now serves an empty key set, so nothing can be trusted through it. It can be deleted with `firebase hosting:sites:delete dashuri-dev-auth --project dashuri-dev`.
- The older local-only spike keys in `spikes/auth-phase0/keys/` (`go_realtime`, `rogue`, `go_api`, `supabase_own`) are trusted only by the local Docker stack. They were never on hosted.

**Not separately verified after removal:** a Realtime join with today's Supabase-issued token. The app's sign-in and API calls work (above), but the E2E does not open a Realtime channel.

**Rule from now on:** Custom OIDC (or any third-party trust) stays **off** until you approve a revised design (§13).

---

## 13. Alternatives that prevent privileged-token escalation (investigation, 2 Dec 2026)

**Root cause.** Supabase Realtime, Storage and the Data API assign the Postgres role from the token's `role` claim for **any** key Supabase trusts. So **every key Supabase trusts is equivalent to `service_role` on those services.** RLS cannot help (`service_role` and `postgres` bypass it), and Realtime does not check `iss`.

The design goal is therefore: **Go must not hold any key that Supabase trusts for user tokens. Ideally the app should not need a Supabase user token at all.**

Today's app uses Supabase user tokens for exactly two things:
- **Realtime:** private `user:<id>` and `call:<id>` broadcast channels.
- **Possibly Storage reads/uploads:** to confirm in Phase 1. Go already brokers uploads in most flows.

Everything else already goes through the Go API.

| # | Design | How it works | Escalation risk | Revocation | Cost / effort **[estimates]** | Verdict |
|---|---|---|---|---|---|---|
| A | Custom OIDC with a Go key (KMS) | Supabase trusts our JWKS | **High** — key = `service_role` on Realtime + Storage (proven) | Token expiry (5 min) | Cheapest | **Rejected** |
| B | **Supabase-issued realtime credential, Go decides** | Go stays the authority for identity and sessions (§2). For Realtime only, Go asks Supabase Auth (admin API, service key Go *already* holds) for a short session for that user and gives it to the app. Supabase signs with its own key and only ever issues `authenticated` | **No new privileged secret.** Escalation needs the Supabase service key, which Go already has today | Go revokes its session **and** calls Supabase admin sign-out; set the dev/prod JWT expiry to 5–10 min so open channels close quickly (H17) | Small. Keeps `auth.users` rows and a Supabase Auth dependency. Replace the password-reset trick with an admin magic-link + server-side verify (to prototype) | **Recommended as the safe minimum** |
| C | **Capability channels + thin events** | App never presents a JWT to Supabase. Go gives each user/call an unguessable topic name (128-bit random, rotated on logout/revocation). Messages carry only a "something changed" hint (no personal data); the app then fetches the real data from the Go API with its Go token | **None from Supabase** — nothing is trusted; only the publishable key is used | Rotate the topic; old topic receives nothing more | Very small infra; moderate app change (events → refetch, ~100–300 ms extra per event). Risk: public channels accept client broadcasts, so someone who learns a topic could send fake hints. Harmless, because the app verifies via the API. Needs Realtime public channels enabled | **Strong option**, cheapest with zero trust |
| D | **Go realtime gateway** | App opens a WebSocket/SSE to Go (Cloud Run supports both, up to 60 min per connection, then reconnect). Go authenticates with its own token, authorizes each topic, re-checks the session, fans out across instances via Postgres `LISTEN/NOTIFY` | **None** — Supabase out of the realtime path | Immediate (Go closes the socket) | Largest build (≈ 3–5 days). Cloud Run bills instance time while sockets are open: roughly one always-busy instance, **≈ $30–60/month** at small scale (to verify) | Best control; higher cost and effort |
| E | Stream (already used for video) for app events | Use Stream Chat/Video custom events. Stream user tokens carry only `user_id`; permissions are set server-side, not by token claims | **None from Supabase**; Stream's own admin secret already lives in Go | Stream token revocation / user deactivation | Depends on Stream plan pricing (to verify); sizeable app change | Possible later; not first |
| F | Supabase's built-in **Firebase** third-party integration | Supabase trusts Google-signed Firebase ID tokens for our project; `role` comes from a Firebase custom claim | **Moves, does not disappear:** anyone with Firebase user-update rights (`setCustomUserClaims`) could set `role: service_role` for a user. Needs Identity Platform blocking functions to set `authenticated` | Firebase ID tokens live 1 h and ignore Go revocation (only `sid` RLS at join) | Identity Platform upgrade; untested on hosted | **Not recommended** without a dedicated test |

**Recommendation:** **B now, C next.**
- **B** removes the escalation path without new infrastructure. It keeps exactly today's trust model (Supabase signs, Go holds the service key it already holds) while Go becomes the authority for sessions, refresh rotation and revocation.
- **C** then removes Supabase user tokens from the app entirely, at near-zero cost.
- **D** stays the fallback if Realtime needs ever outgrow C.
- In all three, Storage goes through **Go-issued signed URLs** (upload and download), so the app needs no Supabase token for files.

**What this changes in the proposal:**
- §2.4 "Realtime option A" is withdrawn. KMS (§12.2) is **not needed** for B or C. It would only be needed later if Go signs its own access tokens with a hardware-held key, which is optional (Secret Manager suffices for a key only Go verifies).
- The 15-min Go access token, the refresh rotation and grace window (C01–C10), the signer guard (S-series) and the Firebase IAM (DEV-series) all carry over unchanged.

**Proposed next evidence step (needs your approval; dev only, no trust changes):**
- **B:** prototype a server-side Supabase realtime session for a dev test account without resetting its password (admin magic-link + server-side verify). Measure latency, and confirm the token's role is `authenticated` and that admin sign-out ends it.
- **C:** a local spike plus a hosted-dev read-only test using a public channel with a random topic and the publishable key only. This needs no dashboard change if public channels are already allowed on dev (to check, read-only).

## 14. Design B prototype (2 Dec 2026, LOCAL stack only)

**Scope.** Everything here ran on the local Supabase spike stack (`spikes/auth-phase0/supabase`, gotrue v2.198.0, realtime v2.167.0). It made **no hosted changes**:
- no dev or production dashboard changes;
- no third-party trust (Custom OIDC stays deleted);
- no KMS resources;
- no deploys or commits;
- the migration has not started.

These are **automated local tests**: not emulator, not real-device and not hosted. Results are in `spikes/auth-phase0/results/b_spike.txt` (and `b_spike_*.json`); the scripts are `b_spike.mjs` and `b_hook.sql`.

### 14.1 How Go mints a realtime session (no password involved)
1. Make sure the user has a synthetic, never-deliverable email (`<user-id>@realtime.dashuri.invalid`, set once with `email_confirm: true`). Phone users have no email, and the admin magic-link needs one.
2. `POST /auth/v1/admin/generate_link {type: magiclink}`, using the service key, which only Go holds.
3. `POST /auth/v1/verify {type: magiclink, token_hash}`, server-side. This returns a normal Supabase session.

Supabase signs the token with its own key and the role is always `authenticated`. No email is sent and **no password is set or reset**, which replaces today's per-login password reset.

### 14.2 Results — default config (B01–B19, 19/19 executed)
| ID | Check | Result |
|---|---|---|
| B01 | Mint for an existing phone-only user | 200; password empty before **and after** |
| B02 | Token shape | `role=authenticated`, Supabase `kid` (ES256), has `session_id`, `amr=otp`, lifetime = project `jwt_expiry` (3600 s locally) |
| B03 | Latency, 10 sequential | median 6 ms, max 9 ms **locally**. Hosted adds two HTTPS round trips from Cloud Run (estimate 100–300 ms, **not measured**) |
| B04–B07 | Channel RLS | own `user:` ✔; other user's `user:` denied; `call:` participant ✔; non-participant denied |
| B08–B09 | Escalation via metadata | Combined `data` + `app_metadata` update → 403. Refreshed token stays `authenticated` and still cannot join `user:B` |
| B10 | User token on Auth admin API | 403 |
| B11 | User token lists Storage buckets | 0 buckets |
| **B12** | **User sets their own Supabase password, then signs in with it** | **Set 200, password grant 200 — FINDING.** With the default config, any user holding a realtime token can create a Supabase sign-in that does not go through Go. That survives Go revocation and suspension (until the Supabase session is deleted) |
| B13 | Refresh after Go deletes the Supabase session (`auth.sessions` row) | 400 `refresh_token_not_found` ✔ |
| B14–B15 | Access token after revocation (default policy) | **Still joins and still receives until `exp`.** Realtime checks only signature and expiry |
| B16–B17 | Policy variant: RLS also requires the `auth.sessions` row to exist | Revoked session's **new join denied** ✔; live session allowed ✔ |
| B18 | Already-subscribed socket whose session is deleted (strict policy) | **Still delivered.** RLS is evaluated at join/token push, not per message |
| B19 | 40 mints from one IP in < 1 min | 40×200. The local stack did not enforce the per-IP verify limit, so the hosted limit below comes from the docs, not a test |

### 14.3 Fix for B12: a custom access-token hook that only lets Go-issued sessions through (B20–B28, 9/9 executed)
`b_hook.sql` adds a Postgres function used as Supabase Auth's **custom access token hook**. It runs every time Supabase issues a token.

**Go-side tables** (in production these would be Go tables in a private schema):
- **Grants:** one-use, 30-second, written by Go immediately before step 2.
- **Sessions:** maps Supabase `session_id` → Go session, with a `revoked` flag.

**Hook rules:**
- **magiclink / otp:** issue only if a live Go grant exists for that user. Consume the grant and record the session.
- **token_refresh:** issue only if the session is recorded and not revoked.
- **Anything else** (password, phone OTP, etc.): refuse.

| ID | Check | Result |
|---|---|---|
| B20 | Mint without a Go grant | 403 ✔ |
| B21 | Mint with a grant | 200, session recorded, 11 ms ✔ |
| B22 | Grant reuse | 403 ✔ (single use) |
| B23–B24 | Channels with hook-issued token | own ✔, other user's denied ✔ |
| B25 | `updateUser({data:{role:'service_role'}})` then refresh | Update 200 (user metadata is user-writable). Token `role` stays `authenticated`. **Rule: RLS must never read `user_metadata`** (none of ours does) |
| **B26** | Self-set password, then password grant | Set 200, **grant 403** ✔ — B12 closed |
| B27 | User changes email to their own address | Not applied. Double confirmation is required, and the synthetic address can't receive mail ✔ |
| B28 | Go revokes → refresh | 403 ✔ |

### 14.4 Revocation model under B
- **Refresh and new sessions:** stopped immediately by the hook (B28) or by deleting `auth.sessions` (B13).
- **New channel joins with an already-issued access token:** stopped immediately only if the `realtime.messages` policy also checks the session row (B16). Otherwise they work until `exp`.
- **Sockets already open:** keep receiving until the token expires (B15, B18). Realtime closes the channel at expiry (hosted H17).

So the worst case is bounded by the access-token lifetime. Supabase's `jwt_expiry` is **project-wide**. Once Go owns auth, Supabase tokens are used only for Realtime, so **5–10 min** is safe. Today it would also shorten the app's current Supabase sessions, so change it only at cut-over.

Suspension:
- Go revokes all of that user's sessions.
- Go publishes a `user:<id>` "signed out" event, so the app drops the socket.
- Because the hook refuses refresh, the user is out of Realtime within ≤ `jwt_expiry`.

### 14.5 Hosted limits that affect B (from Supabase docs; not tested on hosted)
- **`/auth/v1/verify`:** limited **per IP** to 360 per hour with bursts of 30, and **not customizable**. All mints come from Cloud Run egress IPs, so at scale Go would hit this. Fixes:
  - Send `Sb-Forwarded-For: <end-user IP>` with a **secret** API key (`sb_secret_…`; legacy `service_role` is not accepted). This requires turning on "IP Address Forwarding" under Authentication → Rate Limits, which is **a dashboard change that needs your approval**.
  - Alternatively, mint rarely: one mint per Go login, then Supabase refresh.
- **`/auth/v1/token` (refresh):** 1800 per hour per IP, bursts of 30. If the app refreshes its realtime token **itself** (its own IP), this limit isn't shared. The hook still gates every refresh against Go's revocation state.
- **The custom access token hook** is available on the Free plan; enabling it is a dashboard change.

### 14.6 Recommended shape of B (for approval; nothing enabled)
1. **Log in:** Go verifies Firebase and creates its Go session. Go then writes a grant and mints the Supabase realtime session. The app receives the Go tokens plus the Supabase realtime **access + refresh** tokens, used only for Realtime.
2. **Refresh:** the app refreshes the realtime token directly with Supabase. The hook allows it only while the Go session is live.
3. **Logout/revocation:** Go sets `revoked` and deletes the `auth.sessions` row.
4. **Database:**
   - The `realtime.messages` policy adds the `auth.sessions` existence check.
   - Revoke Data API (PostgREST) access for `authenticated` on the app schemas, because Go serves all data. This removes what a leaked realtime token could reach.
   - Storage goes only through Go-signed URLs (already in `photostorage.go`).
5. **Dashboard settings for dev first, then prod, each needing your approval:**
   - enable the custom access token hook;
   - `jwt_expiry` 600 s at cut-over;
   - IP Address Forwarding (if minting per refresh).
   - No third-party trust, no KMS.

**Residual risks of B:**
- **Go holds the Supabase service key** — unchanged from today. It must stay in Secret Manager and never ship to the app.
- **Open sockets live up to `jwt_expiry` after revocation.**
- **The hook is a single point of failure for sign-in to Realtime.** If it errors, Realtime is unavailable but the API still works.
- **Synthetic emails sit in `auth.users`.** They must be excluded from any email feature.

### 14.7 Local changes made by this prototype (local stack only; undo)
- `spikes/auth-phase0/supabase/config.toml` now enables `[auth.hook.custom_access_token]` → `public.spike_rt_hook`. Undo: comment the block back out, then run `supabase stop && supabase start`.
- **Local DB:**
  - fixtures A/B/C were given empty-string token columns (GoTrue can't read NULLs) and synthetic emails;
  - added tables `public.spike_rt_grants` and `public.spike_rt_sessions`;
  - `public.spike_session_active()` now also checks `auth.sessions`.
- Local only. Nothing hosted.

### 14.8 Next evidence step (needs your approval)
A hosted-dev B check needs either:
- **(a)** a dev Cloud Run revision with a mint endpoint; or
- **(b)** a one-off script run with the dev service key that you provide through a local env var I never print.

It also needs the hook enabled on dev (a dashboard change) to confirm B20–B28 on hosted, measure real latency, and observe the per-IP verify limit.

### 14.9 Hosted-dev verification plan for B (for review — NOT executed)

**Method:** a one-off script run from this Mac. Nothing is deployed. Files are in `spikes/auth-phase0/hosted_b/`:
- `setup.sql` — dev DB objects;
- `rollback.sql` — removes them and verifies;
- `b_hosted.mjs` — tests HB00–HB14 and cleanup.

**Not changed:**
- production, in every respect;
- the prod Supabase project;
- Cloud Run;
- the app;
- `jwt_expiry`;
- Realtime policies;
- IP Address Forwarding (stays off);
- no third-party trust;
- no KMS;
- no migration.

**Isolation:**
- **Accounts:** three new users `b-spike-{1,2,3}@b-spike.dashuri.invalid`, with no phone and no password, created by the script and deleted at the end. No real, shared or E2E account is touched.
- **The hook is scoped.** It acts only on tokens whose email ends in `@b-spike.dashuri.invalid`; everything else is returned unchanged. All other dev users, including the current app's password-exchange sign-in, are unaffected.
- **Grant shims:** the `b_spike_grant` / `b_spike_revoke` shims are callable only with the secret key and refuse non-test accounts.
- **Topics:** the call-channel test uses a random, nonexistent call id. Nothing is published to any real user or call topic.

**Secret key handling:**
- Use a **dedicated, temporary** secret key named `b-spike-temp`, not the backend's key. It can be deleted afterwards without affecting the backend.
- The founder pastes it into a `0600` file outside the repo (`~/.dashuri/dev-b-spike.key`). The script refuses wider permissions.
- The key is sent only in the `apikey` header. It is never put in argv, env or logs.
- All output and result files pass through a redactor (key and JWTs).
- Results go to `hosted_b/results/`. The dry run was scanned: no keys or JWTs found.

**Dashboard changes — dev project `aesecwotyjtmmrexogiy` only:**
1. **Temporary secret key.** Project Settings → **API Keys** → tab **"Publishable and secret API keys"** → Secret keys → **"+ New secret key"**, name `b-spike-temp` → Create → copy it. Save it in your own terminal (input hidden):
   ```bash
   mkdir -p ~/.dashuri && chmod 700 ~/.dashuri
   read -rs "K?Paste dev secret key: " && (umask 077; printf %s "$K" > ~/.dashuri/dev-b-spike.key) && unset K
   ```
2. **Hook** (only *after* `setup.sql` is applied). Authentication → **Auth Hooks** → **"Add a new hook"** → **"Customize Access Token (JWT) Claims hook"** → Hook type **Postgres** → Schema `public` → Function `b_spike_access_token_hook` → enable → **Create hook**.

**Execution order (each step after the previous one succeeds):**

| Step | Who | Action | Check |
|---|---|---|---|
| 1 | Me | Apply `setup.sql` to **dev** with Supabase `execute_sql` (not a recorded migration) | Objects exist; grants correct |
| 2 | Founder | Dashboard step 1 (temporary key + file) | Script's key-file checks pass |
| 3 | Founder | Dashboard step 2 (enable hook) | — |
| 4 | Me | Regression: Android **emulator** E2E `login` (+919999900001, Firebase test number, no real SMS) | Normal dev sign-in still works with the hook on |
| 5 | Me | `B_TARGET=dev node b_hosted.mjs` (HB00–HB14; 13 verify calls, under the 30-call burst) | Results file |
| 6 | Me | `B_PHASE=cleanup` (delete the three test users) | 0 left |
| 7 | Founder | Disable and delete the hook (Auth Hooks → hook → Delete) | — |
| 8 | Me | Apply `rollback.sql` | 0 functions / 0 schema / 0 test users |
| 9 | Me | Emulator `login` regression again | Dev sign-in works |
| 10 | Founder | Delete `b-spike-temp` (API Keys → ⋯ → Delete). Then I delete `~/.dashuri/dev-b-spike.key` | Key unusable |

**Rollback procedure:**
- **Emergency (any time dev sign-in misbehaves):** the founder disables the hook in Auth Hooks. That alone restores normal token issuance immediately, because nothing else changes dev auth.
- **Full rollback:** steps 6 → 7 → 8 → 9 → 10, **in that order**.
  - Never drop the function (step 8) while the hook still points at it. That would make *every* dev sign-in fail with "Error running hook URI".
  - `rollback.sql` ends with verification queries; all must return 0.
  - Test users' Supabase sessions and refresh tokens are deleted with the users.

**Dry run already executed on the local stack (automated, local — not hosted):**
- **Test suite:** HB00–HB14 15/15.
- **Non-test accounts with the scoped hook on:** B01–B18 17/18 executed. The password exchange still works for non-test users, which is the dev-safety property. B14 failed only because the local DB still had the stricter session policy from §14.2, unrelated to the hook.
- **Cleanup:** 0 users left.
- **Rollback rehearsal:** the hook was disabled first, then `rollback.sql` returned 0/0/0, then a normal sign-in returned 200.

Results are in `hosted_b/results/local_*.txt|json`.

**Known unknowns the hosted run will answer:**
- whether hosted Auth accepts `generate_link` (the email provider must be enabled on dev — the script stops at HB01/HB02 if not, and I report without changing anything);
- real latency from here;
- whether the hosted hook reports `otp` or `magiclink` (both handled);
- whether the Realtime broadcast REST API accepts the new secret key.

**Optional, separate approval:** `B_PHASE=ratelimit` (35 verifies) to observe the 429 behaviour. It may block `/verify` from this Mac's IP on dev for a few minutes.

### 14.10 Hosted-dev results for B (2 Dec 2026, executed)
Approved plan §14.9, dev project `aesecwotyjtmmrexogiy` only. Production was not touched. IP forwarding stayed off. No third-party trust, no KMS, no migration.

**Test types:**
- **HB-series:** automated script from this Mac against hosted dev.
- **E2E:** Android **emulator** against hosted dev with a Firebase test number (no real SMS).
- **No real-device tests.**

Results are in `spikes/auth-phase0/hosted_b/results/dev_*`.

| Step | Result |
|---|---|
| 1 `setup.sql` | Applied with `execute_sql` (not a recorded migration). Privileges verified: only `supabase_auth_admin` runs the hook (plus `service_role`, which already has full access). Only `service_role` runs the grant/revoke shims. `anon`/`authenticated` have no access. A direct SQL call returned a non-test event unchanged |
| 2–3 Founder | Temporary secret key `b-spike-temp` saved to a `0600` file (checked by size/prefix only; never read or printed). Hook enabled |
| 4 E2E, hook on | **4/4:** signed-out state persists; existing account logs in (current password-exchange sign-in passes through the hook); refresh rotates; logout revokes server-side. The OTP send took 14.8 s (vs 1.5 s earlier) on a freshly booted emulator — before Supabase is involved |
| 5 HB00–HB14 | **15/15** (table below). 13 `/verify` calls |
| 6 Cleanup | 3 test users deleted; 0 of their Supabase sessions left; dev back to 8 users |
| 7 Hook deleted (founder) | Confirmed by probe **HBH**: test-domain mint without a grant now returns 200. The probe user was deleted |
| 8 `rollback.sql` | functions 0 / schema 0 / test users 0; 8 users total |
| 9 E2E after rollback | **4/4** (same four scenarios; OTP send 8.5 s). The first attempt hung at `flutter drive` start-up (app on splash, test body never ran), so it was stopped and rerun — a tool hang, not counted as a result |
| 10 Key | Founder deleted `b-spike-temp`. Confirmed rejected (Auth admin 401, Data API 401), then the local key file was shredded (`rm -P`); `~/.dashuri/` is empty |

| ID | Check (hosted dev) | Result |
|---|---|---|
| HB00 | Isolated test users created | 3 ✔ |
| HB01 | Mint without Go grant | **403** "session not issued by Dashuri (otp)" ✔ |
| HB02 | Mint with grant: token | `role=authenticated`, ES256, **Supabase's own kid** (in project JWKS), `session_id`, `amr=otp`, lifetime 3600 s, 223 ms ✔ |
| HB03 | Mint latency, 8 sequential, this Mac → Mumbai | **median 158 ms, max 209 ms** (Cloud Run → Supabase not measured) |
| HB04 | Own `user:` channel | joined + delivered ✔ |
| HB05 | Other test user's `user:` channel | denied ✔ |
| HB06 | `call:` channel for a random, nonexistent call | denied ✔ |
| HB07–HB08 | Metadata `role=service_role` + refresh | role stays `authenticated`; still denied on `user:U2` ✔ |
| HB09 | User token on Auth admin API | 403 ✔ |
| HB10 | User token lists Storage buckets | 0 ✔ |
| **HB11** | Self-set password, then password grant (B12) | Set 200, **grant 403** ✔ — side door closed on hosted |
| HB12 | Email change | 400, unchanged ✔ |
| HB13 | Refresh after Go revokes | 403 ✔ |
| HB14 | Grant reuse | 403 ✔ |

**Findings:**
1. **Dev data issue — FIXED on dev (founder-approved, 2 Dec):** 4 rows had NULL `confirmation_token`, `recovery_token`, `email_change_token_new` and `email_change`; they were set to `''` (NULLs only). Afterwards there were 0 NULL rows of 8. Emulator login + logout passed 2/2 afterwards. The admin `listUsers` call was not re-tested, because the temporary key had been deleted. Original note: 4 of 8 dev `auth.users` rows have NULL token columns. This makes the Auth admin "list users" endpoint return 500 ("Database error finding users"), and probably also breaks the dashboard user list and any `listUsers` call. It is likely from SQL-seeded rows. Fixing it means setting those columns to `''`, which needs your approval. **Prod checked read-only (2 Dec):** `dashuri-prod` has 2 users and 0 rows with NULL token columns, so no fix is needed. Any SQL that seeds `auth.users` must set these columns to `''`.
2. **Secret keys work for everything B needs:** `sb_secret_` keys in the `apikey` header work for Auth admin, `generate_link`, PostgREST RPC and the Realtime broadcast REST API.
3. **Not yet verified:**
   - latency from Cloud Run;
   - the per-IP `/verify` limit (optional probe not run);
   - `jwt_expiry` shortening (not changed);
   - the `realtime.messages` session-check policy on hosted (local only, B16).

### 14.11 Close-out actions (2 Dec 2026, founder-approved)
- **Dev redeploy of current `main` (`eef2199`):** revision `dashuri-api-00050-puf`, built from a clean `git archive` export (so `backend/.env` could not be uploaded), deployed with `--no-traffic` and tag `e2e-eef2199`. **Live traffic is unchanged: 100 % still on `00048-zay`.** Not promoted, because `main` contains the call-presence code and migration `20261205000100`, which is applied to prod only; promoting needs that migration on dev (hosted migration: your approval).
- **Suspension E2E now passes** (emulator, hosted dev, against the tagged revision): login, persist, **suspended** (held on the account-status page), **unsuspended**, logout — all pass. This closes A13 and risk 3. The shared dev account was set to `suspended` and restored to `active` (verified). Results: `spikes/auth-phase0/results/redeploy_00050_e2e.txt`.
- **Issuer site `dashuri-dev-auth` deleted** (Firebase Hosting, dev). The default `dashuri-dev` site is untouched. `https://dashuri-dev-auth.web.app/jwks.json` now returns 404. The Supabase trust was already deleted earlier.
- **App fix:** DiscoveryCubit emit-after-close fixed with a regression test (`10097f8`).
