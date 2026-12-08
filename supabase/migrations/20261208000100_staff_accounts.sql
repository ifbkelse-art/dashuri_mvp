-- Dashuri Admin: staff accounts that are strictly separate from app users
-- (founder, 8 Dec 2026). Staff sign in with email, password and an
-- authenticator-app code (TOTP), through the API's own sessions. Supabase
-- Auth never issues them a session: their auth.users row (needed only
-- because every "decided_by" column references identity.accounts) has no
-- phone, no email and no identity, and is banned forever. App users can
-- never sign in to the admin app, and staff can never sign in to Dashuri.
--
-- Roles: one owner (everything, plus managing staff) and admins
-- (everything except touching the owner).

create schema if not exists staff;
revoke all on schema staff from public;
grant usage on schema staff to api_service, worker_service;

create table staff.members (
  id                 uuid primary key references identity.accounts (id),
  email              text not null check (email = lower(email) and email like '%_@_%'),
  name               text not null check (length(name) between 1 and 60),
  role               text not null check (role in ('owner', 'admin')),
  status             text not null default 'invited'
                       check (status in ('invited', 'active', 'disabled', 'removed')),
  password_hash      text,
  -- AES-GCM ciphertext of the TOTP secret (key held by the API only).
  totp_secret        bytea,
  -- Pending secret shown during setup, until the first code proves it.
  totp_pending       bytea,
  -- Last accepted TOTP time step: a code is never accepted twice.
  totp_last_step     bigint not null default 0,
  setup_token_hash   text unique,
  setup_expires_at   timestamptz,
  failed_attempts    int not null default 0,
  locked_until       timestamptz,
  last_sign_in_at    timestamptz,
  invited_by         uuid references staff.members (id),
  created_at         timestamptz not null default now(),
  updated_at         timestamptz not null default now()
);
create unique index members_email_live on staff.members (email) where status <> 'removed';
create unique index members_one_owner on staff.members (role) where role = 'owner' and status <> 'removed';
create trigger members_touch before update on staff.members
  for each row execute function platform.touch_updated_at();

-- Sessions and sign-in challenges (password accepted, code still needed).
-- Only SHA-256 hashes of the tokens are stored.
create table staff.sessions (
  id             uuid primary key default gen_random_uuid(),
  member_id      uuid not null references staff.members (id),
  kind           text not null check (kind in ('challenge', 'session')),
  token_hash     text not null unique,
  attempts       int not null default 0,
  user_agent     text,
  created_at     timestamptz not null default now(),
  expires_at     timestamptz not null,
  last_seen_at   timestamptz,
  revoked_at     timestamptz
);
create index sessions_member on staff.sessions (member_id) where revoked_at is null;

-- Append-only record of sign-ins and staff management.
create table staff.events (
  id          bigint generated always as identity primary key,
  member_id   uuid references staff.members (id),
  actor_id    uuid references staff.members (id),
  action      text not null,
  detail      jsonb not null default '{}'::jsonb,
  ip          text,
  created_at  timestamptz not null default now()
);
create trigger events_append_only before update or delete on staff.events
  for each row execute function platform.forbid_mutation();

grant select, insert, update on staff.members, staff.sessions to api_service;
grant select, insert on staff.events to api_service;
grant usage on all sequences in schema staff to api_service;

-- Creates the auth.users + identity.accounts rows a staff member needs for
-- foreign keys, and the invited member. The setup token itself is never
-- stored, only its hash.
create or replace function staff.create_member(
  p_email text, p_name text, p_role text, p_setup_token_hash text,
  p_setup_expires_at timestamptz, p_invited_by uuid
) returns uuid
language plpgsql security definer set search_path = '' as $$
declare
  v_id uuid := gen_random_uuid();
begin
  insert into auth.users (id, instance_id, aud, role, banned_until, raw_app_meta_data,
                          raw_user_meta_data, created_at, updated_at)
  values (v_id, '00000000-0000-0000-0000-000000000000', 'staff', 'staff',
          'infinity'::timestamptz, jsonb_build_object('provider', 'dashuri_staff'),
          '{}'::jsonb, now(), now());
  insert into identity.accounts (id, roles, status, age_eligible)
  values (v_id, array['admin', 'moderator', 'finance'], 'active', true);
  insert into staff.members (id, email, name, role, setup_token_hash, setup_expires_at, invited_by)
  values (v_id, lower(trim(p_email)), trim(p_name), p_role, p_setup_token_hash, p_setup_expires_at, p_invited_by);
  return v_id;
end $$;
revoke all on function staff.create_member(text, text, text, text, timestamptz, uuid) from public;
grant execute on function staff.create_member(text, text, text, text, timestamptz, uuid) to api_service;
