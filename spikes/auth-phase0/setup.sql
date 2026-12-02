-- Phase 0 Realtime spike fixtures (local stack only).
-- A and B keep "existing" UUIDs (as if created by Supabase Auth); C exists
-- only in identity.accounts with an auth.users row too (FK), and D is a
-- Go-only user id with no auth.users row (FK temporarily irrelevant: no
-- account row needed for user:<id> topic auth).
insert into auth.users (id, aud, role, phone, phone_confirmed_at, created_at, updated_at, instance_id)
values
 ('11111111-1111-4111-8111-111111111111','authenticated','authenticated','919000000001',now(),now(),now(),'00000000-0000-0000-0000-000000000000'),
 ('22222222-2222-4222-8222-222222222222','authenticated','authenticated','919000000002',now(),now(),now(),'00000000-0000-0000-0000-000000000000'),
 ('33333333-3333-4333-8333-333333333333','authenticated','authenticated','919000000003',now(),now(),now(),'00000000-0000-0000-0000-000000000000')
on conflict do nothing;
insert into identity.accounts (id) values
 ('11111111-1111-4111-8111-111111111111'),
 ('22222222-2222-4222-8222-222222222222'),
 ('33333333-3333-4333-8333-333333333333')
on conflict do nothing;
insert into calls.calls (id, caller_id, receiver_id, phase, rate_per_minute, rule_set_version)
select 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa','11111111-1111-4111-8111-111111111111','22222222-2222-4222-8222-222222222222','active',500, version
from economy.rule_sets limit 1
on conflict do nothing;

-- Revocation experiment: a stand-in for identity.sessions.
create table if not exists public.spike_sessions (id uuid primary key, revoked boolean not null default false);
revoke all on public.spike_sessions from anon, authenticated;
insert into public.spike_sessions values
 ('5e5e5e5e-0000-4000-8000-000000000001', false),
 ('5e5e5e5e-0000-4000-8000-000000000002', true)
on conflict do nothing;
create or replace function public.spike_session_active() returns boolean
language sql stable security definer set search_path = '' as $$
  select coalesce((select not s.revoked from public.spike_sessions s
     where s.id::text = (auth.jwt() ->> 'sid')), true)  -- tokens without sid (Supabase-issued) unaffected
$$;
-- Policy variant: same as production, plus "session not revoked".
drop policy if exists dashuri_receive_own_channels on realtime.messages;
create policy dashuri_receive_own_channels on realtime.messages
  for select to authenticated
  using (
    realtime.messages.extension = 'broadcast'
    and public.spike_session_active()
    and (
      realtime.topic() = 'user:' || (select auth.uid())::text
      or (realtime.topic() like 'call:%' and calls.is_participant(substring(realtime.topic() from 6)))
    )
  );
