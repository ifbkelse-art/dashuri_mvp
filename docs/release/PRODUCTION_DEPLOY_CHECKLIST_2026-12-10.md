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
| Serving now | `dashuri-api-00034-wex` (100 %). **Rollback target for every backend stage.** |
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
| G | Razorpay in-app checkout off | **Yes** | F |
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
| B1 | Play Console → Dashuri → Monetize with Play → Products → One-time products → each of the six → Purchase options → `buy` | **Inactive** for all six. The 8 V2 products and `diamonds_40_test` are Active. | — |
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

1. Sign up at uptimerobot.com (free plan), with the same second email address. Install the UptimeRobot phone app for push alerts.
2. **Add New Monitor** twice:

| Monitor | Type | URL | Interval | Meaning |
|---|---|---|---|---|
| Dashuri API + database | HTTP(s) | `https://dashuri-api-72063431127.asia-south1.run.app/readyz` | 5 min | Down = API down **or** database unreachable |
| Dashuri API process | HTTP(s) | `https://dashuri-api-72063431127.asia-south1.run.app/healthz` | 5 min | Down = API itself down. If this is up while `/readyz` is down, the **database** is the problem. |

3. Alert contacts: the second email address and the mobile app. No secret is needed.

**Is `/readyz` safe to monitor publicly?** Verified in code and by a test (`TestReadyzRevealsNothing`):
- it needs no token;
- it answers with a status code only: 200 ready or 503 not ready;
- it returns no body, no error text, no version and no infrastructure headers;
- its database ping has a 2-second timeout.

`/healthz` is the same, without the database ping. Two outside checks every 5 minutes add about 600 requests a day, inside the free Cloud Run tier.

## Stage D: ping key into Secret Manager (PROD)

**Cost:** Secret Manager gives 6 active secret versions free. Production already has more than 6, so this adds about **$0.06 (≈ ₹5) a month**. That is a paid resource and needs approval.

The founder runs these commands, so the key never passes through chat or a file:

| # | Command | Expected | Rollback |
|---|---|---|---|
| D1 | `read -rs HC_KEY && printf '%s' "$HC_KEY" \| gcloud secrets create healthchecks-ping-key --project dashuri-prod --replication-policy=automatic --data-file=- && unset HC_KEY` (paste the key when it waits; nothing is shown) | `Created secret [healthchecks-ping-key].` | `gcloud secrets delete healthchecks-ping-key --project dashuri-prod` |
| D2 | `gcloud secrets add-iam-policy-binding healthchecks-ping-key --project dashuri-prod --member serviceAccount:dashuri-api-runtime@dashuri-prod.iam.gserviceaccount.com --role roles/secretmanager.secretAccessor` | Policy shows the runtime account. Grant it by hand: `scripts/prod-secret.sh` grants the wrong account. | `gcloud secrets remove-iam-policy-binding healthchecks-ping-key --project dashuri-prod --member serviceAccount:dashuri-api-runtime@dashuri-prod.iam.gserviceaccount.com --role roles/secretmanager.secretAccessor` |

## Stage E: backend deploy (PROD)

This contains audit fixes 2–5 and the review fixes, `93af172`, and the Stage A monitoring commit (`<sha>` below).

| # | Command | Expected | Rollback |
|---|---|---|---|
| E1 | `cd backend && gcloud builds submit . $P --tag $IMG:prod-<sha>` | `SUCCESS`. No traffic change. Cloud Build free tier. | Nothing to undo. |
| E2 | `gcloud run deploy dashuri-api $P --image $IMG:prod-<sha> --no-traffic --tag audit --update-secrets HEALTHCHECKS_PING_KEY=healthchecks-ping-key:latest` | New revision Ready, **0 % traffic**. All other env vars unchanged. | `gcloud run services update-traffic dashuri-api $P --remove-tags audit` |
| E3 | `T=https://audit---dashuri-api-72063431127.asia-south1.run.app; curl -s -o /dev/null -w '%{http_code}\n' $T/readyz; curl -s -o /dev/null -w '%{http_code}\n' $T/v1/me` | `200` then `401`. | As E2. |
| E4 | `gcloud logging read 'resource.type="cloud_run_revision" AND resource.labels.revision_name="<new revision>" AND severity>=ERROR' --project dashuri-prod --freshness=10m --limit 20` | No entries. | As E2. |
| E5 | `gcloud run services update-traffic dashuri-api $P --to-revisions <new revision>=100` | 100 % on the new revision. Pings start with the next tick. | `gcloud run services update-traffic dashuri-api $P --to-revisions dashuri-api-00034-wex=100` |

## Stage F: health checks after deploy (READ)

| # | Check | Expected |
|---|---|---|
| F1 | `curl -s -o /dev/null -w '%{http_code}\n' $U/readyz` and `$U/healthz` | `200`, `200` |
| F2 | `gcloud logging read 'resource.labels.service_name="dashuri-api" AND jsonPayload.message="jobs tick"' --project dashuri-prod --freshness=10m --format='value(timestamp)'` | About one line per minute, including minutes when no job ran. |
| F3 | `gcloud logging read 'resource.labels.service_name="dashuri-api" AND (severity>=ERROR OR jsonPayload.message="health ping failed")' --project dashuri-prod --freshness=30m --limit 20` | Empty. A `health ping failed` line names only the check, never the key. |
| F4 | Healthchecks.io dashboard | `dashuri-scheduler-tick` and `dashuri-jobs` **up** (green), pinged within the last minute. The recon checks stay "new" until their nightly runs. |
| F5 | UptimeRobot dashboard | Both monitors **up**. |
| F6 | Cloud Console → Cloud Scheduler → `dashuri-jobs-tick` | Last run *Success*. |
| F7 | Dashuri Admin → Finance → Reconciliation | No new open findings since the deploy. |

If F1–F4 fail, use Stage R.

## Stage G: Razorpay in-app checkout off (PROD)

Users on +31 lose the Razorpay tab. Webhooks, refunds, reconciliation and payouts are unchanged (`RAZORPAY_ENABLED` stays on).

| # | Command | Expected | Rollback |
|---|---|---|---|
| G1 | READ: `gcloud run services describe dashuri-api $P --format='value(spec.template.spec.containers[0].env)' \| tr ';' '\n' \| grep -E 'RAZORPAY_(ENABLED\|WEB_CHECKOUT)'` | Today's two values. | — |
| G2 | `gcloud run services update dashuri-api $P --update-env-vars RAZORPAY_WEB_CHECKOUT_ENABLED=false` | New revision at 100 %; `/readyz` 200. | `gcloud run services update dashuri-api $P --update-env-vars RAZORPAY_WEB_CHECKOUT_ENABLED=true`, or traffic back to the Stage E revision. |
| G3 | Phone with +31 → Buy Diamonds | Google Play packs only; no Razorpay tab. | As G2. |

## Stage H: Google Cloud Monitoring scheduler alert (PROD)

Run this only after F2 passes. Otherwise the alert fires falsely.

| # | Command | Expected | Rollback |
|---|---|---|---|
| H1 | `scripts/prod-alerts-setup.sh <current alert address>` (the existing channel is found by name and reused) | `log metric created: dashuri_jobs_tick`, `policy created: Dashuri jobs tick stopped`; nothing duplicated. About $0.10/month. | Monitoring → Alerting → "Dashuri jobs tick stopped" → Delete; Logging → Log-based metrics → `dashuri_jobs_tick` → Delete. |
| H2 | READ: Monitoring → Alerting → that policy | Condition chart shows tick data; state OK. | — |

## Stage I: controlled alert tests (the scheduler is never paused)

| # | Test | Expected | Undo |
|---|---|---|---|
| I1 | Google email path: Monitoring → Alerting → Edit notification channels → "Dashuri alerts email" → **Send test notification** | Test email at the current alert address. | — |
| I2 | Healthchecks path: in a terminal, `read -rs HC_KEY; curl -fsS -X POST --data 'alert test' "https://hc-ping.com/$HC_KEY/dashuri-alert-test/fail"` | Email (and Telegram) "dashuri-alert-test is DOWN" within a minute. | `curl -fsS -X POST "https://hc-ping.com/$HC_KEY/dashuri-alert-test"; unset HC_KEY` → "UP" message. Then **Pause** the test check. |
| I3 | Healthchecks integrations: each integration → **Test!** | Test message per channel. | — |
| I4 | UptimeRobot path: add a temporary monitor on `https://dashuri-api-72063431127.asia-south1.run.app/alert-test-404` (always 404) | "Down" alert by email and app push within about 5 minutes. | **Delete** the temporary monitor. |

These tests touch only the dedicated test checks. The production scheduler, jobs and checks keep running.

## Stage J: Android +32 build (LOCAL)

| # | Command | Expected | Rollback |
|---|---|---|---|
| J1 | Set `apps/mobile/pubspec.yaml` `version:` to `0.1.0+32`, then commit. | — | `git revert` |
| J2 | `cd apps/mobile && flutter build appbundle --release -t lib/main_production.dart --dart-define-from-file=config/production.json` | `build/app/outputs/bundle/release/app-release.aab`. Copy it to `dashuri-production-0.1.0+32.aab`. A release build never shows the Razorpay tab. | — |

## Stage K: upload to Play (FOUNDER, PROD)

| # | Console operation | Expected | Rollback |
|---|---|---|---|
| K1 | Play Console → same track as +31 → Create release → upload the +32 AAB → notes → Review → Roll out | In review, then delivered to testers. | **Halt rollout**. Play cannot downgrade; ship +33 if needed. The backend serves both +31 and +32. |

## Stage L: two-phone acceptance (FOUNDER)

Use `docs/release/Dashuri_two_phone_checklist_+31.pdf`, plus:

| # | Check | Expected |
|---|---|---|
| L1 | Buy Diamonds on +32 | Google Play packs only; no Razorpay tab. |
| L2 | ₹19 `diamonds_1020`, a **real** Google account | 1,020 Diamonds credited once. |
| L3 | Same purchase from a **licence-tester** account | "This was a Google Play test purchase, so no Diamonds were added. You were not charged." No change to the balance. |
| L4 | Call A → B and a 10-Diamond gift | A −10 Diamonds, B +6 Beans; call billing as before. |

## Stage M: financial verification (READ, Supabase SQL editor on prod)

Run these after Stage L, and again the next day.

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
| Razorpay switch must come back | `gcloud run services update dashuri-api $P --update-env-vars RAZORPAY_WEB_CHECKOUT_ENABLED=true` | ~1 min | None |
| Google alert misfires | Monitoring → Alerting → policy → **Disable** | 1 min | None |
| Healthchecks or UptimeRobot misfires | Pause the check or monitor in its dashboard | 1 min | None |
| Retired product reactivated by mistake | Play Console → product → Deactivate | 1 min | None |
| +32 broken | Play Console → Halt rollout; ship +33 | hours | None server-side |
| Money discrepancy | No blind rollback: collect M1–M6, fix through the admin console | — | — |

After any rollback, re-run F1–F4 and record it in `docs/audit/ARCHITECTURE_AUDIT_2026-12.md`.
