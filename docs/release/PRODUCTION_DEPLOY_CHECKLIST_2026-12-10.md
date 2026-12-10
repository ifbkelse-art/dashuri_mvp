# Production deployment checklist: audit fixes + external monitoring (10 Dec 2026)

This checklist releases to production:
- the audit fixes 1–5 and the final-review fixes (`33b4953`, `8271aa2`, `93af172`; already on GitHub, CI green);
- the external monitoring hooks (Healthchecks.io pings; local, uncommitted).

**Rule: every stage below needs the founder's explicit approval before it is run.** No stage starts another by itself.

Each step is labelled by what it touches:
- **PROD**: changes production.
- **READ**: only looks at production.
- **LOCAL**: changes nothing in production.
- **FOUNDER**: done by the founder in a web console.

## Facts

| Fact | Value |
|---|---|
| GCP project / region | `dashuri-prod` / `asia-south1` |
| Service / public URL | `dashuri-api` / `https://dashuri-api-72063431127.asia-south1.run.app` |
| Serving now | `dashuri-api-00036-laf` (100 %, since 10 Dec 11:33 IST). **Rollback target: `00034-wex`.** |
| Never roll back to | `00032-faq` or older: those revisions do not match the Economy V2 database. |
| Database migrations in this release | **None** (nothing under `supabase/` changed since `4ec1da5`). A rollback is code-only. |
| Runtime service account | `dashuri-api-runtime@dashuri-prod.iam.gserviceaccount.com` |
| New env (secret) | `HEALTHCHECKS_PING_KEY` from Secret Manager `healthchecks-ping-key`. Empty means pings are off. |
| Env that must never be set | `PLAY_CREDIT_TEST_PURCHASES`. Production refuses `true`, so the server would not start. |

Shorthand used in commands:

```bash
P="--project dashuri-prod --region asia-south1"
U=https://dashuri-api-72063431127.asia-south1.run.app
IMG=asia-south1-docker.pkg.dev/dashuri-prod/dashuri/dashuri-api
```

## Order of operations

| Stage | What | Touches production? | Depends on |
|---|---|---|---|
| A | Commit and push the monitoring code and this checklist | No (GitHub) | — |
| B | Retired Play products: verify Inactive | Read (fix only if Active) | — |
| C | Healthchecks.io and UptimeRobot accounts and checks | No (external sites) | A |
| D | Ping key into Secret Manager | **Yes** (new secret and IAM grant) | C |
| E | Backend deploy: audit fixes, pings, ping key | **Yes** | A, D |
| F | Health checks after deploy | Read | E |
| G | Dual-billing compliance review (Razorpay stays on) | Read | F |
| H | Google Cloud Monitoring scheduler alert | **Yes** | F |
| I | Controlled alert tests (no scheduler pause) | External test checks only | C, F, H |
| J | Android +32 build | No (local) | G |
| K | Upload +32 to Play | **Yes** (founder) | J |
| L | Two-phone acceptance | Users' view | K |
| M | Financial verification | Read | L |
| R | Rollback (any time) | **Yes** | — |

---

## Stage A: commit and push (LOCAL, GitHub)

| # | Command | Expected | Rollback |
|---|---|---|---|
| A1 | `LANG=en_US.UTF-8 LC_ALL=en_US.UTF-8 ./scripts/validate.sh` | `All checks passed.` | Fix first. |
| A2 | `git add backend/ docs/release/PRODUCTION_DEPLOY_CHECKLIST_2026-12-10.md && git commit` (the two `Package.resolved` files and `firebase-debug.log` excluded) | One commit. | `git revert <sha>` |
| A3 | `git push origin main`, then `gh run list --workflow validate.yml --limit 1` | CI `success`. | `git revert <sha> && git push` |

## Stage B: retired Play products (READ; FOUNDER only if needed)

The retired products are `diamonds_4000`, `diamonds_12500`, `diamonds_26000`, `diamonds_54000`, `diamonds_140000` and `diamonds_290000`. Our records show all six were set to Inactive on 10 Dec.

| # | Console operation | Expected | Rollback |
|---|---|---|---|
| B1 | Play Console → Dashuri → Monetize with Play → Products → One-time products → each of the six → Purchase options → `buy` | **Inactive** for all six. The 8 V2 products are Active. (`diamonds_40_test` is a server-only Razorpay pack, not a Play product.) Verified 10 Dec 2026, Stage B: all six Inactive, one purchase option `buy` each, India, last updated 10 Dec 2026. | — |
| B2 | Only if one shows Active: `buy` → **Deactivate** → Confirm. **Never delete** a product: past purchases and refunds need it. | Inactive. | Same screen → **Activate** |

The server also refuses new purchases of these products, whatever Play shows (`8271aa2`).

## Stage C: external monitoring accounts (FOUNDER; independent of Google Cloud)

Neither service needs any change to Google Cloud. Both are free plans.

### C1. Healthchecks.io

1. Sign up at healthchecks.io. Use an email address **other than** the Google Cloud alert address, so that one mailbox problem cannot hide both.
2. Create a project named **Dashuri production**.
3. Project → **Integrations**:
   - add **Email** for that second address and confirm it;
   - optionally add **Telegram** (free; a push to the phone).
4. Project → **Settings** → **API Access / Ping key** → **Create ping key**. Copy the key into a password manager only. **Do not paste it into chat, email or any file.**
5. Create these 6 checks. For each: **Add Check** → set its **Name** and **Slug** exactly as below → Schedule **Simple**. Each check uses the project's integrations.

| Slug (exact) | Period | Grace | What it means | Who pings it |
|---|---|---|---|---|
| `dashuri-scheduler-tick` | 1 minute | 10 minutes | Cloud Scheduler reaches the API with a valid token. **Says nothing about the jobs.** | API, after every authenticated tick |
| `dashuri-jobs` | 1 minute | 10 minutes | The **latest run of every scheduled job** succeeded. Down at once when any job's latest run failed; the alert names the jobs. | API, after every tick (read from `platform.job_runs`) |
| `dashuri-recon-payments` | 1 day | 3 hours | Razorpay payments reconciliation (03:00 IST). Down when a run finds **new** problems; late when the run did not happen. | the reconciliation job |
| `dashuri-recon-payouts` | 1 day | 3 hours | Payouts reconciliation (03:30 IST), same rules. | the reconciliation job |
| `dashuri-recon-ledger` | 1 day | 3 hours | Ledger balance check (02:30 IST). Down on ledger drift. | the ledger job |
| `dashuri-alert-test` | 1 day | 1 day | Test only (Stage I). Pause it after the test. | the founder, by hand |

What the pings contain:
- **Sent:** job names, counts, and the text "review in Dashuri Admin".
- **Never sent:** user ids, phone numbers, payment or order ids, amounts or IP addresses.

Pings use `?create=0`, so a mistyped slug never creates a new check.

### C2. UptimeRobot (backend and database availability)

| Monitor | Type | URL | Interval | Meaning |
|---|---|---|---|---|
| Dashuri API + database (/readyz) | HTTP(s) | `https://dashuri-api-72063431127.asia-south1.run.app/readyz` | 5 min | Down means the API is down **or** the database is unreachable. |

Alert contact: email to `info.protechted@gmail.com` (not the Google alert address). Phone push needs the UptimeRobot app, signed in.

**`/healthz` cannot be monitored from outside.** Cloud Run's Google front end reserves `/healthz` and answers it with 404 before the request reaches the API. This was seen live on 10 Dec. It still works inside the container. To tell "API down" from "database down", read the API logs, or the `dashuri-scheduler-tick` check: ticks keep arriving while only the database is down, because ticks log before they touch the database.

Set up 10 Dec 2026 (Stage C): six Healthchecks checks created with the slugs, periods and grace times above. They email `info.protechted@gmail.com`. The UptimeRobot monitor was changed from `/healthz` (404) to `/readyz`.

**Is `/readyz` safe to monitor publicly?** Verified in code and by a test (`TestReadyzRevealsNothing`):
- it needs no token;
- it answers with a status code only: 200 ready or 503 not ready;
- it returns no body, no error text, no version and no infrastructure headers;
- its database ping has a 2-second timeout.

One outside check every 5 minutes adds about 300 requests a day, inside the free Cloud Run tier.

## Stage D: ping key into Secret Manager (PROD)

**Cost:** Secret Manager gives 6 active secret versions free. Production already has more than 6, so this adds about **$0.06 (≈ ₹5) a month**. That is a paid resource and needs approval.

The founder runs these commands, so the key never passes through chat or a file:

| # | Command | Expected | Rollback |
|---|---|---|---|
| D1 | `read -rs HC_KEY && printf '%s' "$HC_KEY" \| gcloud secrets create healthchecks-ping-key --project dashuri-prod --replication-policy=automatic --data-file=- && unset HC_KEY` (paste the key when it waits; nothing is shown) | `Created secret [healthchecks-ping-key].` | `gcloud secrets delete healthchecks-ping-key --project dashuri-prod` |
| D2 | `gcloud secrets add-iam-policy-binding healthchecks-ping-key --project dashuri-prod --member serviceAccount:dashuri-api-runtime@dashuri-prod.iam.gserviceaccount.com --role roles/secretmanager.secretAccessor` | Policy shows the runtime account. Grant it by hand: `scripts/prod-secret.sh` grants the wrong account. | `gcloud secrets remove-iam-policy-binding healthchecks-ping-key --project dashuri-prod --member serviceAccount:dashuri-api-runtime@dashuri-prod.iam.gserviceaccount.com --role roles/secretmanager.secretAccessor` |

**Done 10 Dec 2026:** secret `healthchecks-ping-key` version 1 (22 characters, no whitespace) created; `dashuri-api-runtime` has `secretAccessor`. Nothing deployed yet.

## Stage E: backend deploy (PROD)

This contains audit fixes 2–5 and the review fixes, `93af172`, and the Stage A monitoring commit (`<sha>` below).

| # | Command | Expected | Rollback |
|---|---|---|---|
| E1 | `cd backend && gcloud builds submit . $P --tag $IMG:prod-<sha>` | `SUCCESS`. No traffic change. Cloud Build free tier. | Nothing to undo. |
| E2 | `gcloud run deploy dashuri-api $P --image $IMG:prod-<sha> --no-traffic --tag audit --update-secrets HEALTHCHECKS_PING_KEY=healthchecks-ping-key:latest` | New revision Ready, **0 % traffic**. All other env vars unchanged. | `gcloud run services update-traffic dashuri-api $P --remove-tags audit` |
| E3 | `T=https://audit---dashuri-api-72063431127.asia-south1.run.app; curl -s -o /dev/null -w '%{http_code}\n' $T/readyz; curl -s -o /dev/null -w '%{http_code}\n' $T/v1/me` | `200` then `401`. | As E2. |
| E4 | `gcloud logging read 'resource.type="cloud_run_revision" AND resource.labels.revision_name="<new revision>" AND severity>=ERROR' --project dashuri-prod --freshness=10m --limit 20` | No entries. | As E2. |
| E5 | `gcloud run services update-traffic dashuri-api $P --to-revisions <new revision>=100` | 100 % on the new revision. Pings start with the next tick. | `gcloud run services update-traffic dashuri-api $P --to-revisions dashuri-api-00034-wex=100` |

**Done 10 Dec 2026 (~06:03 UTC):**
- Image `prod-e47ac6e` (Cloud Build `e0fbba5a`) deployed as `dashuri-api-00036-laf`, tag `audit`, then 100 % traffic.
- Smoke test passed: `/readyz` 200 with an empty body; `/v1/me` 401.
- Env names are identical to `00034-wex` apart from the added `HEALTHCHECKS_PING_KEY`.
- First ticks: `jobs tick` every minute, status 200; no ERROR logs and no `health ping failed`.
- Healthchecks: `dashuri-scheduler-tick` and `dashuri-jobs` are up ("all 24 jobs: latest run ok").
- Rollback target: `00034-wex`.

## Stage F: health checks after deploy (READ)

| # | Check | Expected |
|---|---|---|
| F1 | `curl -s -o /dev/null -w '%{http_code}\n' $U/readyz` | `200` (`/healthz` is reserved by Cloud Run's front end and returns 404 from outside) |
| F2 | `gcloud logging read 'resource.labels.service_name="dashuri-api" AND jsonPayload.message="jobs tick"' --project dashuri-prod --freshness=10m --format='value(timestamp)'` | About one line per minute, including minutes when no job ran. |
| F3 | `gcloud logging read 'resource.labels.service_name="dashuri-api" AND (severity>=ERROR OR jsonPayload.message="health ping failed")' --project dashuri-prod --freshness=30m --limit 20` | Empty. A `health ping failed` line names only the check, never the key. |
| F4 | Healthchecks.io dashboard | `dashuri-scheduler-tick` and `dashuri-jobs` **up** (green), pinged within the last minute. The recon checks stay "new" until their nightly runs. |
| F5 | UptimeRobot dashboard | `/readyz` monitor **up**. |
| F6 | Cloud Console → Cloud Scheduler → `dashuri-jobs-tick` | Last run *Success*. |
| F7 | Dashuri Admin → Finance → Reconciliation | No new open findings since the deploy. |

If F1–F4 fail, use Stage R.

**Stage F result, 10 Dec 2026 ~06:10 UTC (read-only; nothing changed):**
- PASS: `/readyz` 200, empty body, 3 out of 3 tries. 100 % traffic on `00036-laf`; rollback revision `00034-wex` is Ready.
- PASS: ticks every minute in the last 30 min, all status 200 (25 on `00034-wex`, then 5 on `00036-laf`). Cloud Scheduler `dashuri-jobs-tick` ENABLED, last attempt OK.
- PASS: `platform.job_runs` has 24 jobs, 24 `last_ok`, 0 failing (queried in a read-only session).
- PASS: Healthchecks `dashuri-scheduler-tick` and `dashuri-jobs` up, last ping under 1 min ago. UptimeRobot `/readyz` up.
- PASS: no ERROR logs in 45 min and no `health ping failed`. The only warnings are the expected Cashfree `job skipped` (`rail_disabled`), plus 404s and a 401 from manual requests.
- PASS: 0 open reconciliation findings and 0 new since the deploy. The last payments run (03:00 IST) was `ok` with 0 discrepancies.
- PENDING: Healthchecks `dashuri-recon-ledger`, `-payments` and `-payouts` are still "new". Their jobs ran overnight on the old revision. The first pings come from the scheduled runs on 11 Dec at about 02:30 / 03:00 / 03:30 IST; nothing was triggered by hand.

**Stage F status: PARTIALLY COMPLETE (6/7). Founder decision, 10 Dec 2026 11:45 IST.**
- Checks 1–6: PASS (evidence above).
- Check 7: **DEFERRED / PENDING.** The three reconciliation monitors (`dashuri-recon-ledger`, `-payments`, `-payouts`) are waiting for their first successful scheduled pings from `00036-laf`.
- Do not trigger the reconciliation jobs by hand.
- Carried into Stage M as M0 below, or done earlier once the scheduled pings arrive (from 11 Dec ~02:30–03:30 IST).

## Stage G: dual-billing compliance review (READ ONLY; superseded plan)

**Decision, 10 Dec 2026 (founder):**
- Dual billing is the permanent business model. Customers choose Google Play Billing or Razorpay.
- Razorpay is **not** disabled, and `RAZORPAY_WEB_CHECKOUT_ENABLED` stays `true`.
- Android users are not forced onto Play Billing.
- No payment-code or production-config change without separate approval.
- The earlier plan for this stage, which turned off Razorpay checkout, is withdrawn.

Stage G is now a read-only review of the dual-billing implementation against Google Play's India alternative-billing (user choice billing) requirements. The findings are reported in chat. Any change they lead to needs separate approval.

**G review findings, 10 Dec 2026 ~12:00 IST (read only; nothing changed):**

Repository: the user choice billing integration is built.
- Play Billing Library 9.1.0 (`in_app_purchase_android` 0.5.5).
- App flag `DASHURI_USER_CHOICE_BILLING` is `false` in `config/production.json`.
- Server channel `play_user_choice` with `PLAY_ALT_BILLING_ENABLED`.
- Reporting to `externalTransactions` (create, get and refund) within 24 h by job `report-play-alternative-billing`, with retries and an admin retry.
- GST split uses `PLAY_ALT_BILLING_TAX_BPS`, which is unset and needs the CA's rate.

Production config:
- `RAZORPAY_ENABLED=true`, `RAZORPAY_WEB_CHECKOUT_ENABLED=true`, `PLAY_ALT_BILLING_ENABLED=false`, `CASHFREE_ENABLED=false`.

Play Console:
- Developer account BK Enterprises is a **Personal account**.
- Manage account → Alternative billing: "**You're not eligible to enrol at this time**". No programme is enrolled.

Production data (counts only):
- 4 Razorpay orders, all on channel `web` (live): 3 credited (₹39) and 1 created.
- 0 `play_user_choice` orders and 0 rows in `commerce.play_alt_billing_reports`.
- Play purchases: 2 credited.

Gaps:
1. Not enrolled, and not eligible on a personal account.
2. The +31 app (built at `c759c1a`, before the audit P0-1 fix) offers Razorpay inside the app on the `web` channel, outside Google's choice screen, so those sales are not reported to Google.
3. The +32 code offers Razorpay in the app only through user choice billing, which stays off until enrolment.

The decision on remediation is the founder's. Nothing is changed until it is approved.

**Stage G decision, 10 Dec 2026 (founder): CLOSED, "Yes, that model".**
- **Production ships +32, not +31.** +31 must never be promoted to production.
- **Inside the Android app:** Google Play Billing only. `DASHURI_USER_CHOICE_BILLING` stays `false`, so the in-app Razorpay option is hidden.
- **On the website:** Razorpay stays fully live on `dashuri.in` (`RAZORPAY_ENABLED=true`, `RAZORPAY_WEB_CHECKOUT_ENABLED=true`). Dual billing is preserved across the two channels.
- **No steering:** the app must not link to the website or promote it for purchases. Checked 10 Dec: the app has no such links or text.
- **Later:** user choice billing is switched on only after enrolment. That needs an organisation (D-U-N-S) account and a separate approval.
- No code or config was changed by this decision.

**Stage G, revised founder decision (10 Dec 2026, later the same day; supersedes "Yes, that model" above):**
- Android uses Google Play Billing **exclusively**.
- Razorpay is **disabled, not deleted**, and it is disabled on the website too.
- To be reconsidered after D-U-N-S and organisation-account eligibility.
- Design and switch: `docs/engineering/PLAY_BILLING_ONLY_MODE.md`.

Implementation, local only (not committed or deployed):
- **Backend:** neutral refusal message in `gateway.go`. New integration tests in `money_play_only_integration_test.go`.
- **Website:** `Buy.tsx` says website payments are paused, with tests.
- **Flutter:** no-fallback test.

Status: **PARTIAL**. Still open:
- **G-P1: DONE, 10 Dec 2026 ~18:35 IST (founder: "Approve the switch").**
  - New revision `dashuri-api-00038-don` (tag `playonly`), created with no traffic. It uses the same image as `00036-laf` and changes only `RAZORPAY_WEB_CHECKOUT_ENABLED=false`.
  - Unchanged: `RAZORPAY_ENABLED=true`, `PLAY_ALT_BILLING_ENABLED=false`, `CASHFREE_ENABLED=false`.
  - Smoke test: `/readyz` 200. The only warnings were my own unauthenticated probes (401).
  - Traffic then moved to 100% on `00038-don`. `/readyz` returns 200 on run.app and on dashuri.in/api.
  - **Rollback:** `gcloud run services update-traffic dashuri-api --region asia-south1 --project dashuri-prod --to-revisions dashuri-api-00036-laf=100`. Revisions `00036-laf` (`audit`) and `00034-wex` (`econv2`) are kept.
- **G-P2: DONE, 10 Dec 2026 (founder: "Approved, uploading").** The Play-only wording is applied to the home page, FAQ, pricing (the direct column is hidden), the Buy page, Terms §3 and Refunds. Policy version is 1.4, effective 10 December 2026. The founder is uploading the `dist` build to Netlify.
- **G-P3: DONE.** Commit `5baa4f9` was pushed to main. CI `validate` run 48553319318 passed. The Netlify upload is verified live: the Play-only wording and policy 1.4 are on dashuri.in.
- **G-P4:** the +32 build and Stage L check (L1: Play only).

## Stage H: Google Cloud Monitoring scheduler alert (PROD)

Run this only after F2 passes. Otherwise the alert fires falsely.

| # | Command | Expected | Rollback |
|---|---|---|---|
| H1 | `scripts/prod-alerts-setup.sh <current alert address>` (the existing channel is found by name and reused) | `log metric created: dashuri_jobs_tick`, `policy created: Dashuri jobs tick stopped`; nothing duplicated. About $0.10/month. | Monitoring → Alerting → "Dashuri jobs tick stopped" → Delete; Logging → Log-based metrics → `dashuri_jobs_tick` → Delete. |
| H2 | READ: Monitoring → Alerting → that policy | Condition chart shows tick data; state OK. | — |

**Stage H result, 10 Dec 2026 (founder approved): COMPLETE.**
- **H1:** `scripts/prod-alerts-setup.sh` reused channel "Dashuri alerts email" and uptime check `api-readyz-RjmNpEv3Wsw`. It created log metric `dashuri_jobs_tick` and policy **"Dashuri jobs tick stopped"** (`alertPolicies/1891334395866969803`; absence for 900 s; 1 channel). The existing policies "Dashuri API is down" and "Dashuri production errors" are unchanged.
- **H2:** pre-check: 10 ticks in the last 10 minutes on `00036-laf` (100 %). The metric received its first data points within about 2 minutes, so the policy sees tick data.
- **Found:** Cloud Run still has 0 % tagged revisions `vpctest` (00026), `rzplive` (00028), `payouts` (00030) and `moneyfix` (00032), all reachable by their tag URLs. Revisions 00032 and older do not match the Economy V2 database.
  - **Proposal (separate approval):** remove those four tags. Keep `econv2` (00034-wex, the rollback target) and `audit` (00036-laf).

## Stage I: controlled alert tests (the scheduler is never paused)

| # | Test | Expected | Undo |
|---|---|---|---|
| I1 | Google email path: Monitoring → Alerting → Edit notification channels → "Dashuri alerts email" → **Send test notification** | Test email at the current alert address. | — |
| I2 | Healthchecks path: in a terminal, `read -rs HC_KEY; curl -fsS -X POST --data 'alert test' "https://hc-ping.com/$HC_KEY/dashuri-alert-test/fail"` | Email (and Telegram) "dashuri-alert-test is DOWN" within a minute. | `curl -fsS -X POST "https://hc-ping.com/$HC_KEY/dashuri-alert-test"; unset HC_KEY` → "UP" message. Then **Pause** the test check. |
| I3 | Healthchecks integrations: each integration → **Test!** | Test message per channel. | — |
| I4 | UptimeRobot path: add a temporary monitor on `https://dashuri-api-72063431127.asia-south1.run.app/alert-test-404` (always 404) | "Down" alert by email and app push within about 5 minutes. | **Delete** the temporary monitor. |

These tests touch only the dedicated test checks. The production scheduler, jobs and checks keep running.

**Stage I result, 10 Dec 2026 (founder approved): COMPLETE.** All test notifications were received (founder confirmed).
- **I1:** Google Monitoring "Dashuri alerts email": test notification received.
- **I2:** Healthchecks `dashuri-alert-test`.
  - A fail ping was sent at 11:11 UTC and the DOWN email arrived.
  - A recovery ping was sent at 11:12 UTC and the UP message arrived.
  - The ping key was read from Secret Manager `healthchecks-ping-key` and never printed.
  - The test check is to be left **paused**.
- **I3:** Healthchecks integrations: a test message was received on each.
- **I4:** UptimeRobot "Dashuri API + database" **Test Notification** was received (email and app). This replaced the temporary 404 monitor, so no extra monitor was created.
- **Not touched:** the production scheduler, jobs, checks and monitors.
- **UptimeRobot incident, 9 Dec ~18:14 UTC (3 m 28 s):**
  - It happened during that night's Razorpay-live deploy: revision `00027-duj` failed to start, and `00028-fam` took over.
  - It is not a current fault. No `/readyz` failures are logged since.

## Stage J: Android +32 build (LOCAL)

| # | Command | Expected | Rollback |
|---|---|---|---|
| J1 | Set `apps/mobile/pubspec.yaml` `version:` to `0.1.0+32`, then commit. | — | `git revert` |
| J2 | `cd apps/mobile && flutter build appbundle --release -t lib/main_production.dart --dart-define-from-file=config/production.json` | `build/app/outputs/bundle/release/app-release.aab`. Copy it to `dashuri-production-0.1.0+32.aab`. A release build never shows the Razorpay tab. | — |

**Stage J result, 10 Dec 2026 ~18:52 IST (founder authorised; independent of Stage F, which stays open at 6/7): COMPLETE.**
- **J1:** commit `3a0a9b3`, `apps/mobile/pubspec.yaml` `0.1.0+31` → `0.1.0+32` only. Not pushed.
- **J2:** the build exited 0. The command was the one in J2 above.
  - Artifact: `apps/mobile/build/app/outputs/bundle/release/dashuri-production-0.1.0+32.aab`, 94,819,125 bytes (90.4 MiB).
  - SHA-256: `9f5bc419e3c7457be053de25e81ee561ecf004e96dbbf78ae1d035356d9faef6`.
  - Flutter's "Built …+17.aab" message names a stale file; the new output is `app-release.aab`, copied to the name above.
- **Checks:**
  - Bundle manifest: `com.bkenterprises.dashuri`, versionCode 32, versionName 0.1.0.
  - `jarsigner -verify`: jar verified.
  - Signer: the upload key (CN=Balakumaaran Bharathiyar, O=BK ENTERPRISES), SHA-256 `85:C6:17:F9:…:36:1E`. It is identical to +31 and +28, which Play accepted, and it is not the debug key.
  - Production config compiled in: the production Supabase and API hosts are present; no dev or localhost hosts.

**Build +33 (supersedes +32, which was never uploaded), 10 Dec 2026 ~19:56 IST. Founder: "Build 33 then, which is going to production".**
- **Changes:**
  - In-app legal summaries: policy 1.4, effective 10 December 2026; governing site `dashuri.in`; purchases and refunds through Google Play only.
  - Host Agreement summary and the host settings label: version 1.4, `dashuri.in/host-agreement`.
  - Help & support: Diamonds are bought through Google Play.
  - `pubspec.yaml`: `0.1.0+33`.
- **Tests:** settings 48 and host 284 pass; analyze is clean.
- **Artifact:** `apps/mobile/build/app/outputs/bundle/release/dashuri-production-0.1.0+33.aab`, 94,819,033 bytes.
  - SHA-256: `c116ae1792a04d25fa88209985884fae6f3c37819780cfcd25c8977adaf42c66`.
- **Checks:**
  - `jarsigner -verify`: jar verified.
  - Signed with the upload key `85:C6:17:F9:…:36:1E`, the same as +31.
  - `com.bkenterprises.dashuri`, versionCode 33, versionName 0.1.0, targetSdk 36.
  - The compiled app holds the production hosts and no dev or localhost hosts. It contains no `dashuri.netlify.app` and no "Version 1.1".
- **Upload +33, not +32.**

## Stage K: upload to Play (FOUNDER, PROD)

| # | Console operation | Expected | Rollback |
|---|---|---|---|
| K1 | Play Console → same track as +31 → Create release → upload the +32 AAB → notes → Review → Roll out | In review, then delivered to testers. | **Halt rollout**. Play cannot downgrade; ship +33 if needed. The backend serves both +31 and +32. |

## Stage L: two-phone acceptance (FOUNDER)

Use `docs/release/Dashuri_two_phone_checklist_+31.pdf`, plus:

| # | Check | Expected |
|---|---|---|
| L1 | Buy Diamonds on +32 | Only Google Play Billing is offered in the app (no Razorpay tab, no website link), per the Stage G decision. Razorpay is checked separately on dashuri.in. |
| L2 | ₹19 `diamonds_1020`, a **real** Google account | 1,020 Diamonds credited once. |
| L3 | Same purchase from a **licence-tester** account | "This was a Google Play test purchase, so no Diamonds were added. You were not charged." No change to the balance. |
| L4 | Call A → B and a 10-Diamond gift | A −10 Diamonds, B +6 Beans; call billing as before. |

## Stage M: financial verification (READ, Supabase SQL editor on prod)

Run these after Stage L, and again the next day.

**M0, deferred from Stage F (must not be dropped):**
- Healthchecks `dashuri-recon-ledger`, `dashuri-recon-payments` and `dashuri-recon-payouts` are up, each with a success ping after its scheduled run (~02:30 / 03:00 / 03:30 IST).
- Each ping matches its `platform.job_runs` row (`last_ok`).
- Ledger, payment and payout reconciliation results are correct.
- Financial integrity: M1 shows 0 rows, there are no duplicate credits, and no findings are unresolved.
- Stage F becomes COMPLETE only when M0 passes.

```sql
-- M1 every journal entry balances (expect 0 rows)
select entry_id, currency, sum(amount) from ledger.postings
 group by entry_id, currency having sum(amount) <> 0;
-- M2 purchases since the deploy (L2 credited; L3 rejected with 0 credit)
select created_at, product_id, rail, state, diamonds from commerce.purchases
 where created_at > now() - interval '1 day' order by created_at desc;
-- M3 refused test purchases
select at, target, details from audit.events
 where action = 'purchase.test_not_credited' order by at desc limit 20;
-- M4 reconciliation runs (no 'error')
select kind, started_at, status, checked, discrepancies from finance.reconciliation_runs
 order by started_at desc limit 10;
-- M5 open findings (none new since the deploy)
select kind, provider, reference, created_at from finance.reconciliation_items
 where resolved_at is null order by created_at desc;
-- M6 jobs (last_ok true for all; matches the Healthchecks "dashuri-jobs" check)
select name, last_started_at, last_ok, failures from platform.job_runs order by name;
```

Then compare against Razorpay Dashboard → Payments and Play Console → Order management: every captured payment matches one `credited` row.

If anything is wrong, **do not refund or adjust by hand**. Keep the evidence, investigate, and correct only through the admin console (the ledger is append-only).

## Stage R: rollback

| Problem | Command or operation | Time | Data effect |
|---|---|---|---|
| New backend misbehaves | `gcloud run services update-traffic dashuri-api $P --to-revisions dashuri-api-00034-wex=100` | < 1 min | None (no migrations). Purchases made meanwhile stay valid. |
| Pings misbehave, the rest is fine | `gcloud run services update dashuri-api $P --remove-secrets HEALTHCHECKS_PING_KEY` (pings off; everything else unchanged) | ~1 min | None |
| (Withdrawn: Razorpay checkout is no longer switched off) | `gcloud run services update dashuri-api $P --update-env-vars RAZORPAY_WEB_CHECKOUT_ENABLED=true` | ~1 min | None |
| Google alert misfires | Monitoring → Alerting → policy → **Disable** | 1 min | None |
| Healthchecks or UptimeRobot misfires | Pause the check or monitor in its dashboard | 1 min | None |
| Retired product reactivated by mistake | Play Console → product → Deactivate | 1 min | None |
| +32 broken | Play Console → Halt rollout; ship +33 | hours | None server-side |
| Money discrepancy | No blind rollback: collect M1–M6, fix through the admin console | — | — |

After any rollback, re-run F1–F4 and record it in `docs/audit/ARCHITECTURE_AUDIT_2026-12.md`.
