-- Design B hosted-DEV check: setup. Project aesecwotyjtmmrexogiy (dashuri-dev) ONLY.
-- Applied with execute_sql (not a recorded migration). Undo: rollback.sql.
-- The hook is SCOPED: it acts only on tokens whose email ends with
-- @b-spike.dashuri.invalid (the isolated test accounts) and returns every
-- other event unchanged, so normal dev sign-in is not affected.
create schema if not exists b_spike;
revoke all on schema b_spike from public, anon, authenticated;

create table if not exists b_spike.grants (
  user_id uuid primary key,
  expires_at timestamptz not null
);
create table if not exists b_spike.sessions (
  session_id uuid primary key,
  user_id uuid not null,
  revoked boolean not null default false,
  created_at timestamptz not null default now()
);
revoke all on b_spike.grants, b_spike.sessions from public, anon, authenticated;

-- Custom access token hook (enabled in the dashboard only after review).
create or replace function public.b_spike_access_token_hook(event jsonb)
returns jsonb language plpgsql set search_path = '' as $$
declare
  method text := event->>'authentication_method';
  uid uuid := (event->>'user_id')::uuid;
  sid uuid := nullif(event->'claims'->>'session_id', '')::uuid;
begin
  -- Everyone who is not an isolated test account: unchanged.
  if coalesce(event->'claims'->>'email', '') not like '%@b-spike.dashuri.invalid' then
    return event;
  end if;
  if method = 'token_refresh' then
    if exists (select 1 from b_spike.sessions s where s.session_id = sid and s.user_id = uid and not s.revoked) then
      return event;
    end if;
  elsif method in ('otp', 'magiclink') then
    delete from b_spike.grants g where g.user_id = uid and g.expires_at > now();
    if found then
      insert into b_spike.sessions (session_id, user_id) values (sid, uid) on conflict do nothing;
      return event;
    end if;
  end if;
  return jsonb_build_object('error', jsonb_build_object('http_code', 403,
    'message', 'session not issued by Dashuri (' || coalesce(method, '?') || ')'));
end $$;

grant usage on schema b_spike to supabase_auth_admin;
grant select, insert, update, delete on b_spike.grants, b_spike.sessions to supabase_auth_admin;
grant execute on function public.b_spike_access_token_hook(jsonb) to supabase_auth_admin;
revoke execute on function public.b_spike_access_token_hook(jsonb) from public, anon, authenticated;

-- Spike shims standing in for "Go writes to its own tables". Callable only
-- with the secret key (service_role), and only for test-domain accounts.
create or replace function public.b_spike_grant(p_user uuid)
returns void language plpgsql security definer set search_path = '' as $$
begin
  if not exists (select 1 from auth.users u where u.id = p_user and u.email like '%@b-spike.dashuri.invalid') then
    raise exception 'not a b-spike test account';
  end if;
  insert into b_spike.grants values (p_user, now() + interval '30 seconds')
  on conflict (user_id) do update set expires_at = excluded.expires_at;
end $$;
create or replace function public.b_spike_revoke(p_session uuid)
returns void language sql security definer set search_path = '' as $$
  update b_spike.sessions set revoked = true where session_id = p_session;
$$;
revoke execute on function public.b_spike_grant(uuid), public.b_spike_revoke(uuid) from public, anon, authenticated;
grant execute on function public.b_spike_grant(uuid), public.b_spike_revoke(uuid) to service_role;
notify pgrst, 'reload schema';
