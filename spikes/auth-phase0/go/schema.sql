-- Phase 0 prototype of the proposed tables, in an isolated schema of the
-- LOCAL spike database only. Mirrors docs/auth/GO_AUTH_PROPOSAL.md §4.
drop schema if exists auth_spike cascade;
create schema auth_spike;

create table auth_spike.sessions (
  id              uuid primary key default gen_random_uuid(),
  user_id         uuid not null,
  device_id       text not null,
  created_at      timestamptz not null,
  last_used_at    timestamptz not null,
  idle_expires_at timestamptz not null,
  expires_at      timestamptz not null,           -- absolute cap
  revoked_at      timestamptz,
  revoked_reason  text
);
create index on auth_spike.sessions (user_id) where revoked_at is null;

create table auth_spike.refresh_tokens (
  id          uuid primary key default gen_random_uuid(),
  session_id  uuid not null references auth_spike.sessions (id),
  token_hash  bytea not null unique,
  parent_id   uuid references auth_spike.refresh_tokens (id),
  issued_at   timestamptz not null,
  used_at     timestamptz,
  expires_at  timestamptz not null,
  grace_enc   bytea                  -- sealed raw token for the 10 s grace window; nulled after
);

-- One-time Firebase ID token use + idempotent retry of the exchange.
create table auth_spike.firebase_token_uses (
  token_hash   bytea primary key,
  idem_key     text not null,
  result_enc   bytea,                 -- AES-GCM sealed response, for an identical retry
  created_at   timestamptz not null,
  expires_at   timestamptz not null
);

-- Fixed-window counters (Postgres RateStore).
create table auth_spike.rate_counters (
  key         text not null,
  window_start timestamptz not null,
  count       int not null,
  expires_at  timestamptz not null,
  primary key (key, window_start)
);

-- Append-only audit of every token issuance and refusal.
create table auth_spike.signing_audit (
  id         bigserial primary key,
  at         timestamptz not null default now(),
  kind       text not null check (kind in ('realtime','access')),
  outcome    text not null check (outcome in ('issued','refused')),
  user_id    uuid,
  session_id uuid,
  kid        text not null,
  jti        text,
  expires_at timestamptz,
  reason     text
);
create or replace function auth_spike.forbid_mutation() returns trigger language plpgsql as $$
begin raise exception 'signing_audit is append-only'; end $$;
create trigger signing_audit_append_only before update or delete on auth_spike.signing_audit
  for each row execute function auth_spike.forbid_mutation();
