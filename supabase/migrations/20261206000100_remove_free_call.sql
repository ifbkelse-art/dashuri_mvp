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
