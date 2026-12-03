-- Hard SMS limit (checklist #17, 3 Dec 2026). Firebase now calls a "before
-- SMS" hook that counts each code (identity.take_sms_allowance). The app's
-- own pre-check must then only LOOK, or every code would count twice.
-- Returns how many codes are left today (never negative); writes nothing.
create or replace function identity.peek_sms_allowance(p_phone_hash text, p_day date, p_limit integer)
returns integer
language sql stable security definer set search_path = '' as $$
  select case
    when p_limit is null or p_limit < 1 or p_phone_hash !~ '^[0-9a-f]{64}$' or p_day is null then 0
    else greatest(p_limit - coalesce((select a.sent from identity.sms_daily_allowance a
                                       where a.phone_hash = p_phone_hash and a.day = p_day), 0), 0)
  end
$$;
revoke all on function identity.peek_sms_allowance(text, date, integer) from public;
grant execute on function identity.peek_sms_allowance(text, date, integer) to api_service;
