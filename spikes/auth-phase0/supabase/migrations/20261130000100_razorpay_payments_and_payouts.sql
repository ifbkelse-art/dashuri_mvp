-- Razorpay Payments (Diamond purchases) and RazorpayX (host payouts), 30 Nov 2026.
--
-- Design rules:
--  * The double-entry ledger (ledger.*) stays the only source of truth for
--    Diamonds and Beans. Tables here record provider facts (orders, payments,
--    refunds, disputes, payouts) so every ledger entry can be traced to the
--    provider event that justified it, and reconciled against it.
--  * Provider tables are provider-neutral (`provider` column) so a gateway or
--    payout provider can be replaced without a schema rewrite.
--  * Historical Google Play and Cashfree rows are kept as they are: financial
--    history is never deleted. Those rails are no longer wired in the API.
--  * Webhook payloads are immutable once stored; only the processing outcome
--    of a delivery is updated.

create schema if not exists finance;

-- ---------------------------------------------------------------- ledger
-- withdrawal_released: reserved Beans return to available (rejected, cancelled
--   or abandoned withdrawal). payout_reversed: the bank returned a processed
--   payout, so its Beans come back into the reservation for a retry or release.
alter table ledger.journal_entries drop constraint journal_entries_entry_type_check;
alter table ledger.journal_entries add constraint journal_entries_entry_type_check check (entry_type in (
  'purchase_credit','promo_grant','call_settlement','free_call_compensation',
  'bean_release','withdrawal_requested','payout_paid','payout_failed',
  'purchase_reversal','bean_clawback','promo_expiry','adjustment','gift_send',
  'withdrawal_released','payout_reversed'));

-- ---------------------------------------------------------------- purchases
alter table commerce.purchases drop constraint if exists purchases_rail_check;
alter table commerce.purchases
  add constraint purchases_rail_check check (rail in ('google_play', 'cashfree', 'razorpay'));

-- A server-created gateway order for one Diamond package. The amount always
-- comes from economy.diamond_packages at creation time and is snapshotted.
create table commerce.gateway_orders (
  order_id            text primary key check (order_id ~ '^dsh_[a-f0-9]{24}$'), -- our receipt id
  provider            text not null check (provider in ('razorpay')),
  provider_order_id   text unique,                       -- Razorpay "order_…"
  user_id             uuid not null references identity.accounts (id),
  product_id          text not null references economy.diamond_packages (product_id),
  amount_paise        bigint not null check (amount_paise > 0),
  currency            text not null default 'INR' check (currency = 'INR'),
  diamonds            bigint not null check (diamonds > 0),
  environment         text not null check (environment in ('test', 'live')),
  -- created: order exists, no successful payment yet
  -- credited: a captured payment of the exact amount was verified and the ledger credited
  -- failed: provider refused/mismatched; expired: never paid within the window
  state               text not null default 'created' check (state in ('created', 'credited', 'failed', 'expired')),
  purchase_id         uuid unique references commerce.purchases (id),
  paid_payment_id     text,                              -- the captured payment that credited this order
  failure_reason      text,
  refunded_paise      bigint not null default 0 check (refunded_paise >= 0),
  refund_state        text not null default 'none' check (refund_state in ('none', 'partial', 'full')),
  dispute_state       text not null default 'none' check (dispute_state in ('none', 'open', 'won', 'lost', 'closed')),
  created_at          timestamptz not null default now(),
  updated_at          timestamptz not null default now(),
  expires_at          timestamptz not null,
  credited_at         timestamptz,
  check (refunded_paise <= amount_paise),
  check ((state = 'credited') = (purchase_id is not null))
);
create index on commerce.gateway_orders (user_id, created_at desc);
create index on commerce.gateway_orders (state, created_at) where state = 'created';
create index on commerce.gateway_orders (created_at desc);
create trigger gateway_orders_touch before update on commerce.gateway_orders
  for each row execute function platform.touch_updated_at();

-- Latest provider snapshot of each payment attempt against an order
-- (a customer may fail several attempts before one succeeds).
create table commerce.gateway_payments (
  provider_payment_id   text primary key,                -- Razorpay "pay_…"
  provider              text not null check (provider in ('razorpay')),
  order_id              text not null references commerce.gateway_orders (order_id),
  status                text not null,                   -- created | authorized | captured | refunded | failed
  method                text,
  amount_paise          bigint not null check (amount_paise >= 0),
  currency              text not null,
  fee_paise             bigint check (fee_paise >= 0),   -- gateway fee incl. GST on fee
  tax_paise             bigint check (tax_paise >= 0),   -- GST part of fee
  amount_refunded_paise bigint not null default 0 check (amount_refunded_paise >= 0),
  error_code            text,
  error_reason          text,
  provider_created_at   timestamptz,
  captured_at           timestamptz,
  first_seen_at         timestamptz not null default now(),
  last_synced_at        timestamptz not null default now()
);
create index on commerce.gateway_payments (order_id);
create index on commerce.gateway_payments (status);

create table commerce.gateway_refunds (
  provider_refund_id   text primary key,                 -- Razorpay "rfnd_…"
  provider             text not null check (provider in ('razorpay')),
  provider_payment_id  text not null references commerce.gateway_payments (provider_payment_id),
  order_id             text not null references commerce.gateway_orders (order_id),
  amount_paise         bigint not null check (amount_paise > 0),
  status               text not null check (status in ('pending', 'processed', 'failed')),
  initiated_by         text not null,                    -- staff user id or 'provider'
  reason               text,
  created_at           timestamptz not null default now(),
  updated_at           timestamptz not null default now(),
  processed_at         timestamptz
);
create index on commerce.gateway_refunds (order_id);
create trigger gateway_refunds_touch before update on commerce.gateway_refunds
  for each row execute function platform.touch_updated_at();

create table commerce.gateway_disputes (
  provider_dispute_id  text primary key,                 -- Razorpay "disp_…"
  provider             text not null check (provider in ('razorpay')),
  provider_payment_id  text not null,
  order_id             text references commerce.gateway_orders (order_id),
  amount_paise         bigint not null check (amount_paise >= 0),
  status               text not null,                    -- open | under_review | won | lost | closed
  phase                text,
  reason_code          text,
  respond_by           timestamptz,
  created_at           timestamptz not null default now(),
  updated_at           timestamptz not null default now()
);
create trigger gateway_disputes_touch before update on commerce.gateway_disputes
  for each row execute function platform.touch_updated_at();

-- ---------------------------------------------------------------- payouts
-- One payout method per host. Raw account numbers are never stored: only the
-- provider's contact / fund-account ids and masked display details.
alter table payouts.beneficiaries
  add column method                     text check (method in ('bank_account', 'vpa')),
  add column contact_id                 text,
  add column fund_account_id            text unique,
  add column holder_name                text,
  add column account_last4              text check (account_last4 ~ '^[0-9]{4}$'),
  add column ifsc                       text check (ifsc ~ '^[A-Z]{4}0[A-Z0-9]{6}$'),
  add column vpa_masked                 text,
  add column validation_id              text,
  add column validation_status          text not null default 'not_started'
    check (validation_status in ('not_started', 'pending', 'completed', 'failed')),
  add column validation_account_status  text check (validation_account_status in ('active', 'invalid')),
  add column registered_name            text,            -- name the bank returned on penny drop
  add column name_review                text not null default 'pending' check (name_review in ('pending', 'approved', 'rejected')),
  add column reviewed_by                uuid references identity.accounts (id),
  add column reviewed_at                timestamptz,
  add column status                     text not null default 'active' check (status in ('active', 'disabled')),
  add column updated_at                 timestamptz not null default now();
create trigger beneficiaries_touch before update on payouts.beneficiaries
  for each row execute function platform.touch_updated_at();

-- Withdrawal lifecycle:
--   requested → approved → processing → paid
--   requested → rejected | cancelled                (Beans released to available)
--   processing → attention (attempt failed/reversed; Beans still reserved)
--   attention  → processing (retry) | failed (released)
alter table payouts.withdrawals drop constraint if exists withdrawals_status_check;
alter table payouts.withdrawals
  add constraint withdrawals_status_check check (status in
    ('requested', 'approved', 'processing', 'attention', 'paid', 'failed', 'rejected', 'cancelled', 'reversed', 'in_cycle'));
alter table payouts.withdrawals
  add column fund_account_id   text,
  add column reviewed_by       uuid references identity.accounts (id),
  add column reviewed_at       timestamptz,
  add column review_note       text,
  add column release_entry_id  uuid references ledger.journal_entries (id),
  add column updated_at        timestamptz not null default now();
create trigger withdrawals_touch before update on payouts.withdrawals
  for each row execute function platform.touch_updated_at();
-- At most one open withdrawal per host (no concurrent withdrawals).
create unique index withdrawals_one_open_per_host on payouts.withdrawals (host_id)
  where status in ('requested', 'approved', 'processing', 'attention');

-- One row per attempt to pay a withdrawal through the provider. Each attempt
-- has its own idempotency key, so a retry after a failure is a new payout at
-- the provider while a repeated request for the same attempt is not.
create table payouts.payout_attempts (
  id                  uuid primary key default gen_random_uuid(),
  withdrawal_id       uuid not null references payouts.withdrawals (id),
  provider            text not null check (provider in ('razorpayx')),
  idempotency_key     text not null unique,
  provider_payout_id  text unique,                       -- RazorpayX "pout_…"
  status              text not null default 'creating' check (status in
    ('creating', 'queued', 'pending', 'processing', 'processed', 'reversed', 'failed', 'rejected', 'cancelled')),
  mode                text not null check (mode in ('IMPS', 'NEFT', 'RTGS', 'UPI')),
  amount_paise        bigint not null check (amount_paise > 0),
  fees_paise          bigint check (fees_paise >= 0),
  tax_paise           bigint check (tax_paise >= 0),
  utr                 text,
  failure_reason      text,
  initiated_by        uuid references identity.accounts (id),
  paid_entry_id       uuid references ledger.journal_entries (id),
  reversal_entry_id   uuid references ledger.journal_entries (id),
  created_at          timestamptz not null default now(),
  updated_at          timestamptz not null default now(),
  settled_at          timestamptz
);
create index on payouts.payout_attempts (withdrawal_id, created_at desc);
create index on payouts.payout_attempts (status) where status in ('creating', 'queued', 'pending', 'processing');
-- At most one live attempt per withdrawal.
create unique index payout_attempts_one_live on payouts.payout_attempts (withdrawal_id)
  where status in ('creating', 'queued', 'pending', 'processing', 'processed');
create trigger payout_attempts_touch before update on payouts.payout_attempts
  for each row execute function platform.touch_updated_at();

-- ---------------------------------------------------------------- finance
-- Verified webhook deliveries from every provider (dedupe by provider event id).
-- Deliveries with a bad signature are rejected and never stored.
create table finance.webhook_events (
  id            bigint generated always as identity primary key,
  provider      text not null check (provider in ('razorpay', 'razorpayx')),
  event_id      text not null,
  event_type    text not null,
  entity_id     text,                                    -- payment / payout / refund id
  payload       jsonb not null,
  received_at   timestamptz not null default now(),
  processed_at  timestamptz,
  outcome       text check (outcome in ('applied', 'ignored', 'error')),
  error         text,
  attempts      int not null default 1,
  unique (provider, event_id)
);
create index on finance.webhook_events (received_at desc);
create index on finance.webhook_events (outcome) where outcome = 'error';

create function finance.webhook_payload_immutable() returns trigger
language plpgsql as $$
begin
  if new.payload is distinct from old.payload or new.event_id is distinct from old.event_id
     or new.provider is distinct from old.provider or new.event_type is distinct from old.event_type then
    raise exception 'webhook payloads are immutable' using errcode = 'P0001';
  end if;
  return new;
end $$;
create trigger webhook_events_immutable before update on finance.webhook_events
  for each row execute function finance.webhook_payload_immutable();
create trigger webhook_events_no_delete before delete on finance.webhook_events
  for each row execute function platform.forbid_mutation();

-- Daily reconciliation between the ledger, our provider tables and the provider.
create table finance.reconciliation_runs (
  id            uuid primary key default gen_random_uuid(),
  kind          text not null check (kind in ('payments', 'payouts')),
  window_start  timestamptz not null,
  window_end    timestamptz not null,
  started_at    timestamptz not null default now(),
  finished_at   timestamptz,
  status        text not null default 'running' check (status in ('running', 'ok', 'discrepancies', 'error')),
  checked       int not null default 0,
  discrepancies int not null default 0,
  summary       jsonb not null default '{}'::jsonb,
  error         text
);
create index on finance.reconciliation_runs (kind, started_at desc);

create table finance.reconciliation_items (
  id            bigint generated always as identity primary key,
  run_id        uuid not null references finance.reconciliation_runs (id),
  kind          text not null,                           -- e.g. captured_not_credited, amount_mismatch
  provider      text not null,
  reference     text not null,                           -- order / payment / payout id
  details       jsonb not null default '{}'::jsonb,
  created_at    timestamptz not null default now(),
  resolved_at   timestamptz,
  resolved_by   uuid references identity.accounts (id),
  resolution    text
);
create index on finance.reconciliation_items (created_at desc) where resolved_at is null;
-- The same open problem is reported once, not once per daily run.
create unique index reconciliation_items_open_once on finance.reconciliation_items (kind, provider, reference)
  where resolved_at is null;

-- ---------------------------------------------------------------- access control
do $$
declare t record;
begin
  for t in select * from (values
      ('commerce', 'gateway_orders'), ('commerce', 'gateway_payments'), ('commerce', 'gateway_refunds'),
      ('commerce', 'gateway_disputes'), ('payouts', 'payout_attempts'),
      ('finance', 'webhook_events'), ('finance', 'reconciliation_runs'), ('finance', 'reconciliation_items')) as v(s, n)
  loop
    execute format('alter table %I.%I enable row level security', t.s, t.n);
    execute format('alter table %I.%I force row level security', t.s, t.n);
    execute format('create policy service_all on %I.%I for all to api_service, worker_service using (true) with check (true)', t.s, t.n);
    execute format('create policy reporting_read on %I.%I for select to reporting_readonly using (true)', t.s, t.n);
    execute format('revoke all on %I.%I from anon, authenticated', t.s, t.n);
    execute format('grant select on %I.%I to reporting_readonly', t.s, t.n);
  end loop;
end $$;

grant usage on schema finance to api_service, worker_service, reporting_readonly;
grant select, insert, update, delete on commerce.gateway_orders, commerce.gateway_payments, commerce.gateway_refunds,
  commerce.gateway_disputes, payouts.payout_attempts to api_service, worker_service;
-- Webhook inbox: no delete (trigger also forbids it).
grant select, insert, update on finance.webhook_events, finance.reconciliation_runs, finance.reconciliation_items
  to api_service, worker_service;
grant usage on all sequences in schema finance to api_service, worker_service;
