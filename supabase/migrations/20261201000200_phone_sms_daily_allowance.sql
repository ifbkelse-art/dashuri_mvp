-- Per-number daily limit on sign-in SMS (Firebase phone auth, 1 Dec 2026).
-- The API calls identity.take_sms_allowance before the app asks Firebase to
-- send a code. Numbers are stored only as a SHA-256 hash (phone numbers live
-- only in auth.users). One row per number per day (IST); a number's older
-- rows are removed when it is next counted.
create table if not exists identity.sms_daily_allowance (
  phone_hash text    not null check (phone_hash ~ '^[0-9a-f]{64}$'),
  day        date    not null,
  sent       integer not null default 0 check (sent >= 0),
  primary key (phone_hash, day)
);
alter table identity.sms_daily_allowance enable row level security;
revoke all on identity.sms_daily_allowance from public;

-- Records one SMS and returns how many are left today, or NULL when the
-- limit is already reached (nothing is recorded then). Atomic under
-- concurrency: the conditional upsert only increments while below the limit.
create or replace function identity.take_sms_allowance(p_phone_hash text, p_day date, p_limit integer)
returns integer
language plpgsql volatile security definer set search_path = '' as $$
declare
  v integer;
begin
  if p_limit is null or p_limit < 1 or p_phone_hash !~ '^[0-9a-f]{64}$' or p_day is null then
    return null;
  end if;
  delete from identity.sms_daily_allowance where phone_hash = p_phone_hash and day < p_day;
  insert into identity.sms_daily_allowance as a (phone_hash, day, sent)
  values (p_phone_hash, p_day, 1)
  on conflict (phone_hash, day) do update set sent = a.sent + 1
    where a.sent < p_limit
  returning a.sent into v;
  if v is null then
    return null;
  end if;
  return p_limit - v;
end $$;
revoke all on function identity.take_sms_allowance(text, date, integer) from public;
grant execute on function identity.take_sms_allowance(text, date, integer) to api_service;
