# Production backups and alerts (checklist #8, #9)

Written 3 Dec 2026. Production only (`dashuri-prod`).

## Backups

The free Supabase plan has no point-in-time restore and its own backups can't be downloaded, so we take our own.

| | |
|---|---|
| What | Nightly logical dump: app schemas (schema + data), migration history, `auth.users`, `auth.identities`, `storage.buckets`, `storage.objects` (rows only) |
| Not included | Photo/video **files** in Supabase Storage, and the Realtime/Storage policies (they come back from the migrations) |
| When | 03:00 IST every day (Cloud Scheduler `dashuri-db-backup-nightly` → Cloud Run job `dashuri-db-backup`) |
| Where | `gs://dashuri-prod-db-backups/db/YYYY/MM/DD/<stamp>/` – `schema.sql.gz`, `app-data.sql.gz`, `platform-data.sql.gz` |
| Kept | 30 days (bucket lifecycle rule), public access blocked |
| DB login | Role `backup_reader`: read-only (`pg_read_all_data`, bypasses RLS so the dump is complete), max 2 connections. URL in secret `backup-database-url` |
| Job identity | `dashuri-db-backup@dashuri-prod`: may only **create** objects in the bucket (cannot read, overwrite or delete backups) |
| Files | `infrastructure/backup/` (image), `scripts/prod-backup-deploy.sh`, `scripts/prod-backup-role.sh`, `scripts/db-restore.sh` |

### Restore (disaster recovery)

1. Create a new Supabase project and run `scripts/prod-db-setup.sh` against it (applies all migrations).
2. Pick a backup: `gcloud storage ls gs://dashuri-prod-db-backups/db/`.
3. `scripts/db-restore.sh gs://dashuri-prod-db-backups/db/<date>/<stamp>`. Paste the new project's `postgres` connection line when asked.
   - It refuses to run if the target already has sign-in accounts, so it can't overwrite a live database.
   - It loads everything in one transaction: all or nothing.
4. Point the API's `database-url` secret and the app config at the new project, then deploy.

Tested on 3 Dec 2026 on the local Supabase stack (Postgres 17), all automated:

- **Backup:** the backup image ran as `backup_reader`.
- **Restore:** the database was reset to migrations only and the backup restored as the non-superuser `postgres`. All 84 covered tables matched (row counts and content checksums).
- **Overwrite guard:** a second restore into the now non-empty database was refused.
- **Failure path:** a wrong password makes the job exit 1 with an ERROR log.

Live on 3 Dec 2026 (production):

- **First backup:** `db/2026/12/03/2026-12-03T153402Z`, 73,793 bytes, logged at INFO.
- **Failure test:** a run with a wrong bucket logged at ERROR. Run overrides apply to that run only; the job still points at the real bucket.
- **Restore drill:** that real backup was restored into the local stack. Every table's row count matched the backup file (6 accounts, 23 calls, 92 ledger postings, …). The local copy was wiped afterwards.

The drill found that production's migration history differs from the repo. Three migrations were applied with tool-generated version numbers: `20261201190707` moderation_strikes, `20261201190721` moderation_terms_seed, `20261201233201` call_presence. The repo has `20261204000100`, `20261204000200` and `20261205000100`. The restore therefore compares migrations by **name** and keeps the target's own history.

**Open item:** `supabase db push` and `scripts/prod-db-setup.sh` both match migrations by version, so against production they would try to re-apply those three. Before the next production migration, either rename the three history rows to the repo versions (needs approval), or apply new migrations one by one.

Not yet tested: a restore into a real hosted Supabase project.

## Alerts

Email to the channel "Dashuri alerts email" → **ifbkelse@gmail.com** (set up by `scripts/prod-alerts-setup.sh <email>` on 3 Dec 2026). A test alert email arrived on 3 Dec.

A log alert created seconds before a matching log entry can miss it. Wait a few minutes after creating one before testing.

| Policy | Fires when |
|---|---|
| Dashuri API is down | Uptime check on `/readyz` (every 5 min from Asia-Pacific, Europe, USA) fails in 2+ regions |
| Dashuri production errors | Any `severity>=ERROR` log from Cloud Run `dashuri-api` (5xx, failed jobs, webhook errors, panics), any Cloud Run job (backup) or Cloud Scheduler (failed tick/backup trigger). At most one email per 30 min; closes after 30 min quiet |

Baseline before setup: 7 ERROR entries in the 7 days to 3 Dec, so this should stay quiet.

Cost: $0.10/month per condition (Cloud Monitoring pricing from May 2026), so about $0.20/month. Uptime checks, the backup job, storage and the third Scheduler job fit in free tiers or cost a few rupees a month.
