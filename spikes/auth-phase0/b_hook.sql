-- LOCAL spike: custom access token hook so only Go-issued Supabase sessions get tokens.
create table if not exists public.spike_rt_grants (user_id uuid primary key, expires_at timestamptz not null);
create table if not exists public.spike_rt_sessions (session_id uuid primary key, user_id uuid not null, revoked boolean not null default false);
revoke all on public.spike_rt_grants, public.spike_rt_sessions from anon, authenticated, public;
create or replace function public.spike_rt_hook(event jsonb) returns jsonb
language plpgsql security definer set search_path = '' as $$
declare
  method text := event->>'authentication_method';
  uid uuid := (event->>'user_id')::uuid;
  sid uuid := nullif(event->'claims'->>'session_id','')::uuid;
begin
  if method = 'token_refresh' then
    if exists (select 1 from public.spike_rt_sessions s where s.session_id = sid and s.user_id = uid and not s.revoked) then
      return event;
    end if;
  elsif method in ('otp', 'magiclink') then
    delete from public.spike_rt_grants g where g.user_id = uid and g.expires_at > now();
    if found then
      insert into public.spike_rt_sessions (session_id, user_id) values (sid, uid) on conflict do nothing;
      return event;
    end if;
  end if;
  return jsonb_build_object('error', jsonb_build_object('http_code', 403,
    'message', 'session not issued by Dashuri (' || coalesce(method, '?') || ')'));
end $$;
grant usage on schema public to supabase_auth_admin;
grant all on public.spike_rt_grants, public.spike_rt_sessions to supabase_auth_admin;
grant execute on function public.spike_rt_hook(jsonb) to supabase_auth_admin;
revoke execute on function public.spike_rt_hook(jsonb) from authenticated, anon, public;
