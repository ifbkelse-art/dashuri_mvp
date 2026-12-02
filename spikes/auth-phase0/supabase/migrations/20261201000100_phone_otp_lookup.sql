-- Phone sign-in through the API (1 Dec 2026). After the phone number is
-- verified (Firebase phone auth) the API must find the Supabase Auth user
-- for that number to issue a session. Phone numbers live only
-- in auth.users, so the API reads the id through this narrow definer function
-- instead of a table grant. Input: digits only, country code first, no "+",
-- exactly as Supabase Auth stores auth.users.phone.
create or replace function identity.auth_user_id_by_phone(p_phone text) returns uuid
language plpgsql stable security definer set search_path = '' as $$
declare
  v uuid;
begin
  if p_phone is null or p_phone !~ '^[0-9]{8,15}$' then
    return null;
  end if;
  execute 'select id from auth.users where phone = $1 and deleted_at is null limit 1'
    into v using p_phone;
  return v;
exception when undefined_column then
  return null;
end $$;
revoke all on function identity.auth_user_id_by_phone(text) from public;
grant execute on function identity.auth_user_id_by_phone(text) to api_service;
