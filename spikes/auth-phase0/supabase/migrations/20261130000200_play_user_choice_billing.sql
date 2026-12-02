-- Google Play user choice billing (India), 30 Nov 2026 (Approach B).
--
-- Dashuri offers Google Play Billing AND Razorpay as the alternative billing
-- system. When the user picks the alternative in Google Play's choice screen,
-- Play issues an externalTransactionToken; the Razorpay order carries it and,
-- once the payment is captured and Diamonds are credited, the transaction is
-- reported to Google Play (externalTransactions.create) within 24 hours.
-- Refunds of such transactions are reported too (externalTransactions.refund).
-- Both providers credit the same ledger (commerce.purchases + ledger.*).

-- ---------------------------------------------------------------- orders
alter table commerce.gateway_orders
  -- play_user_choice: created from the Android app after the user chose the
  --   alternative in Google Play's choice screen (token required, reported);
  -- web: created outside the Play app (only when web checkout is enabled).
  add column channel text not null default 'web' check (channel in ('web', 'play_user_choice')),
  add column play_external_transaction_token text unique,
  -- userTaxAddress.administrativeArea Google requires for India (e.g. 'TAMIL NADU').
  add column billing_state text,
  add constraint gateway_orders_play_channel_fields check (
    channel <> 'play_user_choice'
    or (play_external_transaction_token is not null and billing_state is not null));

-- ---------------------------------------------------------------- reporting queue
create table commerce.play_alt_billing_reports (
  id                        uuid primary key default gen_random_uuid(),
  order_id                  text not null references commerce.gateway_orders (order_id),
  kind                      text not null check (kind in ('transaction', 'refund')),
  refund_id                 text,                                   -- Razorpay refund id or dispute id (refund reports)
  external_transaction_id   text not null check (external_transaction_id ~ '^[a-zA-Z0-9_-]{1,63}$'),
  status                    text not null default 'pending'
                              check (status in ('pending', 'retrying', 'reported', 'failed')),
  request                   jsonb not null,                          -- exactly what is sent to Google
  due_at                    timestamptz not null,                    -- payment authorization + 24 h
  attempts                  int not null default 0,
  next_attempt_at           timestamptz not null default now(),
  last_error                text,
  google_transaction_state  text,                                    -- TRANSACTION_REPORTED | TRANSACTION_CANCELED
  google_response           jsonb,
  reported_at               timestamptz,
  created_at                timestamptz not null default now(),
  updated_at                timestamptz not null default now(),
  check ((kind = 'refund') = (refund_id is not null))
);
-- One transaction report per order, one refund report per refund.
create unique index play_alt_billing_reports_once
  on commerce.play_alt_billing_reports (order_id, kind, coalesce(refund_id, ''));
create index play_alt_billing_reports_due
  on commerce.play_alt_billing_reports (next_attempt_at) where status in ('pending', 'retrying');
create index on commerce.play_alt_billing_reports (status, due_at);
create trigger play_alt_billing_reports_touch before update on commerce.play_alt_billing_reports
  for each row execute function platform.touch_updated_at();

-- What was sent to Google never changes after it is queued.
create function commerce.alt_report_request_immutable() returns trigger
language plpgsql as $$
begin
  if new.request is distinct from old.request or new.order_id is distinct from old.order_id
     or new.kind is distinct from old.kind or new.external_transaction_id is distinct from old.external_transaction_id then
    raise exception 'alternative billing report requests are immutable' using errcode = 'P0001';
  end if;
  return new;
end $$;
create trigger play_alt_billing_reports_immutable before update on commerce.play_alt_billing_reports
  for each row execute function commerce.alt_report_request_immutable();
create trigger play_alt_billing_reports_no_delete before delete on commerce.play_alt_billing_reports
  for each row execute function platform.forbid_mutation();

alter table commerce.play_alt_billing_reports enable row level security;
alter table commerce.play_alt_billing_reports force row level security;
create policy service_all on commerce.play_alt_billing_reports for all to api_service, worker_service using (true) with check (true);
create policy reporting_read on commerce.play_alt_billing_reports for select to reporting_readonly using (true);
revoke all on commerce.play_alt_billing_reports from anon, authenticated;
grant select, insert, update on commerce.play_alt_billing_reports to api_service, worker_service;
grant select on commerce.play_alt_billing_reports to reporting_readonly;
