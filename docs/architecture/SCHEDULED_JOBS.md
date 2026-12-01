# Scheduled jobs

**3 Dec 2026.** The backend has about 24 batch jobs (`backend/internal/jobs`). Until now nothing ran them in the cloud. Cloud Scheduler wasn't enabled, and the one Cloud Run job (`dashuri-poll-voided`) only ran by hand. As a result:
- calls that dropped without a proper end never settled, so the caller's Diamonds stayed reserved;
- a call's reservation top-up and low-balance warning never ran;
- hosts whose app was killed stayed "online";
- account deletions never ran;
- the ledger was never reconciled.

## Design (cheapest that works)

Giving every job its own Cloud Run job and scheduler entry would cost money. Every-minute jobs mean about 130,000 container starts a month, which is beyond the free tier, and scheduler entries cost $0.10 a month each after the first 3. Instead, the jobs run **inside the API**:

1. **Tick.** A single Cloud Scheduler job calls `POST /internal/jobs/tick` every minute.
   - **Auth:** the request carries a Google OIDC token. The audience is the tick URL and the email is the scheduler's service account; the same verifier as Play RTDN checks it.
   - **What runs:** the tick runs every job that is due. Fast sweeps go first, then the rest by name.
   - **Time budget:** a tick has 2 minutes. Jobs that don't fit are reported as `out_of_time` and run on the next tick.
   - **Response:** `200` if everything ran or wasn't due. `500` if a job failed, so the Scheduler console shows it; the next tick retries.
2. **Request sweeps.** While API traffic flows, the fast jobs also run in the background, at most once every 5 s across all instances. These jobs are `settle-stale-calls` (one pass), `mark-offline-hosts` and `moderation-missing-frames`. The app polls a live call every 5 s, so ring timeouts, connect timeouts, reservation top-ups and the 30 s low-balance warning stay timely during calls. `JOBS_REQUEST_SWEEP=false` turns this off.
3. **One run per due slot.** `platform.job_runs` holds each job's last start. A single atomic upsert claims the slot, so a due job starts once even with several instances or overlapping ticks. The table also keeps the last result, error, duration, run count and consecutive failures.
4. **Schedules** come from `Job.Schedule`: `every N min`, `hourly`, or `daily HH:MM` (IST). A unit test parses every registered schedule. On the first tick after deploy, every job counts as due once. All jobs are idempotent.

`worker <job>` still runs a single job by hand. With `worker`, `settle-stale-calls` loops for 55 s.

## Settings

| Env | Value |
|---|---|
| `JOBS_TICK_AUDIENCE` | `https://<service-url>/internal/jobs/tick` (exactly the URL Scheduler calls) |
| `JOBS_TICK_SERVICE_ACCOUNT` | `dashuri-scheduler@<project>.iam.gserviceaccount.com` |
| `JOBS_REQUEST_SWEEP` | default `true` |

If both tick settings are empty, the endpoint is not mounted. Setting only one of them is a config error.

Migration: `20261203000100_job_runs.sql`.

## Setup (one time per environment)

```sh
PROJECT=dashuri-dev REGION=asia-south1
URL=https://dashuri-api-n5foxjcqja-el.a.run.app   # the service URL
gcloud services enable cloudscheduler.googleapis.com --project $PROJECT
gcloud iam service-accounts create dashuri-scheduler --project $PROJECT \
  --display-name "Dashuri jobs tick"
gcloud scheduler jobs create http dashuri-jobs-tick --project $PROJECT --location $REGION \
  --schedule "* * * * *" --time-zone "Asia/Kolkata" \
  --uri "$URL/internal/jobs/tick" --http-method POST \
  --oidc-service-account-email dashuri-scheduler@$PROJECT.iam.gserviceaccount.com \
  --oidc-token-audience "$URL/internal/jobs/tick" \
  --attempt-deadline 180s --max-retry-attempts 0
```

The service account needs no roles. The API is public, and the code checks the token's signature, audience and email.

## Cost

- **Cloud Scheduler:** 1 job; the first 3 jobs per billing account are free.
- **Cloud Run:** about 43,200 tick requests a month. Most ticks find nothing due and finish in well under a second. CPU is billed only during requests, so this should stay inside the free tier (2 M requests, 180,000 vCPU-seconds, 360,000 GiB-seconds). Check the billing page a day after enabling.
- **Side effect:** the API and the Supabase free project never go idle, so the free project won't be paused for inactivity.

## Checking it

- **Scheduler console:** the last run status of `dashuri-jobs-tick`.
- **SQL:** `select name, last_started_at, last_ok, last_error, failures from platform.job_runs order by name;`
- **Logs:** `jobs tick` and `job failed` lines in Cloud Run logs.

## Later

- An admin console page for `platform.job_runs`.
- An alert when `failures > 3` for any job.
- `reels-process-media` needs ffmpeg, which is only in the media image (`Dockerfile.media`). In the API it does nothing until Reels and R2 are switched on; at that point it needs its own Cloud Run job.
- `dashuri-poll-voided` (the manual Cloud Run job) can be deleted once the tick is live.
