-- Production one-off, 3 Dec 2026. Run as ONE transaction, only after the
-- API revision without the Free Call Card (image prod-13a1b76) is serving.
--
-- 1. Renumber three history rows that were applied with tool-generated
--    versions, so db push / prod-db-setup.sh see the repo's versions.
--    History only: no schema or data change.
-- 2. Apply 20261206000100_remove_free_call and record it.
-- Checked before: no free-call cards, requests, calls, opted-in hosts or
-- compensation entries in production.
begin;

update supabase_migrations.schema_migrations set version = '20261204000100'
 where version = '20261201190707' and name = 'moderation_strikes';
update supabase_migrations.schema_migrations set version = '20261204000200'
 where version = '20261201190721' and name = 'moderation_terms_seed';
update supabase_migrations.schema_migrations set version = '20261205000100'
 where version = '20261201233201' and name = 'call_presence';

do $chk$ begin
  if (select count(*) from supabase_migrations.schema_migrations
       where version in ('20261204000100','20261204000200','20261205000100')) <> 3 then
    raise exception 'history renumbering did not match 3 rows';
  end if;
end $chk$;

-- Remove the Free Call Card (founder decision, 3 Dec 2026).
--
-- Production held no free-call data when this was written (no cards,
-- requests, free calls or opted-in hosts). Apply AFTER the API revision that
-- no longer reads these columns is serving traffic.
--
-- Kept on purpose:
--   * ledger.journal_entries may still contain historical
--     'free_call_compensation' rows (dev); the entry_type check keeps
--     allowing the value so history stays valid. New ones are never posted.
--   * economy.rule_sets rows are immutable versions and keep their
--     'free_call' settings; the API no longer reads them.

-- Free Call Card tables (cards, host_daily_counts, requests), the
-- phone_hash() helper, their policies, triggers and grants.
drop schema if exists freecall cascade;

-- Calls: every call is paid now. Dropping is_free_call also drops the check
-- "is_free_call or rate_per_minute >= 500"; the minimum rate comes back
-- without the exemption. NOT VALID: older dev rows may hold free calls at 0.
alter table calls.calls drop column if exists is_free_call;
alter table calls.calls drop column if exists free_call_compensated;
alter table calls.calls
  add constraint calls_paid_rate_minimum check (rate_per_minute >= 500) not valid;

-- Hosts no longer opt in to a free-call pool.
alter table hosting.hosts drop column if exists free_call_opt_in;

insert into supabase_migrations.schema_migrations (version, name, statements)
values ('20261206000100', 'remove_free_call', array[$mig$-- Remove the Free Call Card (founder decision, 3 Dec 2026).
--
-- Production held no free-call data when this was written (no cards,
-- requests, free calls or opted-in hosts). Apply AFTER the API revision that
-- no longer reads these columns is serving traffic.
--
-- Kept on purpose:
--   * ledger.journal_entries may still contain historical
--     'free_call_compensation' rows (dev); the entry_type check keeps
--     allowing the value so history stays valid. New ones are never posted.
--   * economy.rule_sets rows are immutable versions and keep their
--     'free_call' settings; the API no longer reads them.

-- Free Call Card tables (cards, host_daily_counts, requests), the
-- phone_hash() helper, their policies, triggers and grants.
drop schema if exists freecall cascade;

-- Calls: every call is paid now. Dropping is_free_call also drops the check
-- "is_free_call or rate_per_minute >= 500"; the minimum rate comes back
-- without the exemption. NOT VALID: older dev rows may hold free calls at 0.
alter table calls.calls drop column if exists is_free_call;
alter table calls.calls drop column if exists free_call_compensated;
alter table calls.calls
  add constraint calls_paid_rate_minimum check (rate_per_minute >= 500) not valid;

-- Hosts no longer opt in to a free-call pool.
alter table hosting.hosts drop column if exists free_call_opt_in;
$mig$]);

commit;
