# Production security review (#4)

Reviewed 2 Dec 2026 against the live `dashuri-prod` deployment (revision `dashuri-api-00002-ngt`) and the production Supabase project. Read-only checks; nothing was changed by the review itself.

## Result

Passed on the application and database. The two Google Cloud findings were fixed the same day with the founder's approval (see Fixed).

## Checked and passed

| Area | Check | Result |
|---|---|---|
| Unsafe flags | `DASHURI_ENV=production`; `OTP_UNLIMITED_NUMBERS` not set; `ARRIVAL_PHOTO_AUTO_APPROVE_UNSCANNED=false` (the server also refuses `true` in production); `RAZORPAY_ENABLED`, `CASHFREE_ENABLED`, `PAYOUTS_ENABLED`, `PLAY_ALT_BILLING_ENABLED` all false; gifts, arrival photos, in-call chat, Reels off | Pass |
| Moderation | `MODERATION_ENABLED=true`, provider `stream` | Pass |
| Secrets | Database URL, Supabase secret key, Stream secret and Play key come from Secret Manager; none is a plain environment value; only the runtime account can read them | Pass |
| Public endpoints (no token) | `/internal/jobs/tick`, Stream webhook, Play webhook: 401. Razorpay and Cashfree webhooks: 503 (off). Admin routes: 401. `/debug`, `/metrics`, `/openapi.yaml`, `/.env`: 404 | Pass |
| CORS | A foreign origin gets no CORS headers | Pass |
| Supabase Auth | Email sign-up 422, phone sign-up 422, phone OTP with create-user 422 "signups not allowed", anonymous sign-in disabled | Pass |
| Supabase data API | `identity` schema not exposed (406); the publishable key cannot read the root endpoint | Pass |
| Database | Security advisor: no findings. Row-level security on in every application schema. `anon` and `authenticated` hold no table grants and no usage on any application schema (so the `PUBLIC` execute on internal trigger functions is unreachable). `api_service` and `worker_service` are not superusers and do not bypass RLS. Four storage buckets, all private | Pass |
| Firebase | Android API key restricted to the package and both SHA-1 fingerprints; phone sign-in SMS region India only | Pass |
| Budget | Account budget of 500 INR covers the project | Pass |

## Fixed (2 Dec 2026)

- Finding 1: the service now runs as `dashuri-api-runtime` (revision `dashuri-api-00003-v2x`). It can read only the four secrets and has `firebasecloudmessaging.admin`. `Editor` was removed from the default Compute account. Verified: `/readyz` 200 and the job tick runs. Push sending with the new account was not exercised (no device token in production yet); check it in the real-call test.
- Finding 2: the unused browser key was deleted (Google keeps deleted keys for 30 days). Only the restricted Android key remains.

## Findings (as found)

1. **Runtime account is over-privileged (medium).** The service runs as the default Compute account, which has the project-wide `Editor` role. A bug or leaked token in the API would reach every resource in the project. Fix: a dedicated account `dashuri-api-runtime` with only secret access on the four secrets and `firebasecloudmessaging.admin`, then drop `Editor` from the Compute account. Needs the founder's approval (IAM change).
2. **Unrestricted Firebase browser key (low).** `Browser key (auto created by Firebase)` has no restrictions. The app does not use a web client. Fix: delete it, or restrict it to the Identity Toolkit API.

## Accepted by design

- The API is public (`allUsers` can invoke); every route checks its own token or signature.
- Production receives Play notifications for dev-app purchases through the shared Pub/Sub topic. It ignores purchases it does not know.
- Stream track events are not delivered; billing uses join time, as in development.

## Build access after removing Editor (2 Dec 2026)

With `Editor` gone, Cloud Build (which runs as the default Compute account) could not read its source. The founder granted that account `roles/cloudbuild.builds.builder` (project) and `roles/storage.objectViewer` on `gs://dashuri-prod_cloudbuild` only. The running API still uses `dashuri-api-runtime`, which has no build or storage rights.
