-- Dashuri final clean wipe (approved by the founder 12 Dec 2026: owner staff only).
--
-- Run ONLY: (1) right before the production release goes live, (2) after a fresh
-- backup + restore check, (3) with the founder's explicit go-ahead.
-- Everything runs in ONE transaction: any failed check aborts and nothing changes.
--
-- Rehearse with the last line changed to ROLLBACK (see :finish below).
--
-- NOTE: reel review history (decisions/cases) is append-only, so it is truncated for all
--        reels; the 9 kept reels stay published and playable.
-- KEEPS: the 9 Dashuri promotion reels + the official Dashuri account (owner of those reels),
--        schema + migrations, economy.* (packs, rule sets), gifts.catalogue,
--        identity.cities, moderation.blocked_terms + moderation.policy, the
--        system ledger accounts (balances reset to 0), the OWNER staff row.
-- WIPES: every user, profile, host, call, chat, reel, report, purchase,
--        payment, withdrawal, ledger entry/posting/balance, adjustment
--        proposal, audit/staff history, devices, idempotency keys, job history.
--
-- TRUNCATE does not fire the row-level append-only triggers, so no protection
-- is lifted or dropped; the triggers stay in place the whole time.

begin;

-- 0. Safety: the owner row must exist, or we would lock everyone out.
do $$
begin
  if (select count(*) from staff.members where role = 'owner' and status <> 'removed') <> 1 then
    raise exception 'expected exactly one owner staff row';
  end if;
end $$;

-- 1. ONE truncate for every data table (they reference each other, so Postgres
--    needs them in a single statement). Kept tables are not listed.
truncate
  staff.sessions, staff.events,
  ledger.postings, ledger.journal_entries, ledger.xp_events, ledger.diamond_reservations,
  ledger.promo_grant_expiries, ledger.adjustment_proposals, ledger.balances,
  payouts.payout_attempts, payouts.withdrawals, payouts.beneficiaries, payouts.cycles,
  commerce.gateway_refunds, commerce.gateway_disputes, commerce.gateway_payments,
  commerce.gateway_orders, commerce.cashfree_webhooks, commerce.cashfree_orders,
  commerce.play_alt_billing_reports, commerce.play_notifications, commerce.purchases,
  finance.reconciliation_items, finance.reconciliation_runs, finance.webhook_events,
  gifts.transactions, gifts.price_changes,
  calls.media_events, calls.participant_presence, calls.settlements, calls.calls,
  chat.read_markers, chat.messages, chat.conversations,
  hosting.arrival_photos, hosting.favourites, hosting.online_sessions,
  hosting.verification_evidence, hosting.verification_applications,
  hosting.kyc_sessions,
  reels.appeals, reels.feed_events, reels.follows, reels.likes, reels.views,
  reels.reports, reels.provider_webhooks, reels.moderation_decisions, reels.moderation_cases,
  safety.appeals, safety.blocks, safety.enforcement_actions, safety.reports,
  moderation.decisions, moderation.events, moderation.evidence,
  moderation.frame_checks, moderation.user_strikes,
  notify.inbox, notify.devices,
  platform.idempotency_keys, platform.job_runs, audit.events,
  identity.consents, identity.data_requests, identity.sms_daily_allowance;

-- 2. KEEP set = the owner's staff identity + the official Dashuri account that
--    owns the 9 promotion (guide) reels (founder 12 Dec: keep those 9 reels).
--    Everyone and everything else goes. Children are deleted before parents.
create temp table keep_users on commit drop as
  select id from staff.members where role = 'owner'
  union select '2be8b31a-5ae5-426b-af0d-b86768d86587'::uuid;   -- official Dashuri account

delete from staff.members where role <> 'owner';
delete from reels.videos               where creator_id not in (select id from keep_users);
update reels.videos set like_count = 0, view_count = 0, completed_count = 0, share_count = 0;
delete from reels.creator_profiles     where user_id not in (select id from keep_users);
delete from hosting.hosts              where user_id not in (select id from keep_users);
delete from identity.profile_photos    where user_id not in (select id from keep_users);
delete from identity.profiles          where user_id not in (select id from keep_users);
delete from ledger.accounts            where owner_user_id is not null;   -- wallets are re-created on first use
delete from identity.accounts          where id not in (select id from keep_users);

-- 3. System ledger accounts start again at zero: balance rows are created on the
--    first posting, so emptying ledger.balances above is enough.

-- 4. Checks. Any failure raises and the whole transaction aborts.
do $$
declare n bigint;
begin
  select count(*) into n from ledger.accounts where owner_user_id is not null;
  if n <> 0 then raise exception 'user ledger accounts left: %', n; end if;
  select count(*) into n from ledger.postings;
  if n <> 0 then raise exception 'postings left: %', n; end if;
  select count(*) into n from identity.accounts;
  if n > 2 then raise exception 'identity rows: % (expected owner + Dashuri account only)', n; end if;
  select count(*) into n from reels.videos;
  if n <> 9 then raise exception 'reels left: % (expected the 9 Dashuri promotion reels)', n; end if;
  select count(*) into n from reels.videos where creator_id <> '2be8b31a-5ae5-426b-af0d-b86768d86587';
  if n <> 0 then raise exception 'reels of other creators left: %', n; end if;
  select count(*) into n from ledger.balances where balance <> 0;
  if n <> 0 then raise exception 'non-zero balances: %', n; end if;
  select count(*) into n from staff.members;
  if n <> 1 then raise exception 'staff members: % (expected owner only)', n; end if;
  select count(*) into n from economy.diamond_packages;
  if n = 0 then raise exception 'packs missing'; end if;
  select count(*) into n from gifts.catalogue;
  if n = 0 then raise exception 'gift catalogue missing'; end if;
  select count(*) into n from identity.cities;
  if n = 0 then raise exception 'cities missing'; end if;
  -- the append-only protections must still be there
  select count(*) into n from pg_trigger
   where tgname in ('journal_entries_append_only','postings_append_only','xp_events_append_only','audit_append_only') and not tgisinternal;
  if n <> 4 then raise exception 'append-only triggers missing (found %)', n; end if;
end $$;

-- Summary for the operator to read before finishing.
select
  (select count(*) from staff.members)              as staff_members,
  (select count(*) from identity.accounts)          as identity_rows_owner_and_dashuri,
  (select count(*) from reels.videos)               as reels_kept,
  (select count(*) from ledger.accounts)            as ledger_accounts_system_only,
  (select count(*) from economy.diamond_packages)   as packs_kept,
  (select count(*) from gifts.catalogue)            as gifts_kept,
  (select count(*) from identity.cities)            as cities_kept;

rollback;  -- REHEARSAL. For the real run (with the founder's go) change this line to: commit;
