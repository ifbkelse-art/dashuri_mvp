-- Scheduled jobs run inside the API (docs/architecture/SCHEDULED_JOBS.md):
-- one Cloud Scheduler job calls POST /internal/jobs/tick every minute and
-- the API runs whichever jobs are due. This table records the last start of
-- each job, so a due job starts once across all API instances (an atomic
-- upsert claims it), and the last outcome for the admin/ops view.
create table if not exists platform.job_runs (
  name              text        primary key check (length(name) between 1 and 64),
  last_started_at   timestamptz not null,
  last_finished_at  timestamptz,
  last_ok           boolean,
  last_error        text        check (last_error is null or length(last_error) <= 500),
  last_duration_ms  bigint,
  runs              bigint      not null default 0,
  failures          integer     not null default 0
);

alter table platform.job_runs enable row level security;
revoke all on platform.job_runs from public;
grant select, insert, update on platform.job_runs to api_service, worker_service;
drop policy if exists service_all on platform.job_runs;
create policy service_all on platform.job_runs
  for all to api_service, worker_service using (true) with check (true);
