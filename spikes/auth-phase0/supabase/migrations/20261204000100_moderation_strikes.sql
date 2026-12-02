-- Moderation strikes and automatic suspension (production moderation spec,
-- 1 Dec 2026). docs/safety/MODERATION.md.
--
-- One row per moderation incident (moderation.events). The unique
-- dedupe_key makes recording idempotent: a retried chat send, a second
-- flagged frame of the same call or a re-run job cannot add a second strike.
-- moderation.user_strikes is the per-user counter, updated in the same
-- transaction with the user's row locked, so concurrent incidents count
-- exactly once each. Reaching the policy threshold (default 5) suspends the
-- account through the existing identity.accounts.status +
-- safety.enforcement_actions path.

-- Policy: one row, editable by admins through the API (audited).
create table if not exists moderation.policy (
  id                   boolean primary key default true check (id),
  suspend_threshold    integer not null default 5 check (suspend_threshold between 1 and 100),
  chat_strikes         boolean not null default true,   -- rejected prohibited chat message
  photo_strikes        boolean not null default true,   -- arrival photo rejected (classifier or staff)
  video_strikes        boolean not null default true,   -- video-call violation in the screening window
  updated_at           timestamptz not null default now(),
  updated_by           uuid references identity.accounts (id)
);
insert into moderation.policy (id) values (true) on conflict (id) do nothing;

create table if not exists moderation.events (
  id              uuid primary key default gen_random_uuid(),
  user_id         uuid not null references identity.accounts (id),
  source          text not null check (source in ('chat','in_call_chat','arrival_photo','video_call','admin')),
  category        text not null check (length(category) between 1 and 64),
  related_type    text check (related_type in ('conversation','arrival_photo','call')),
  related_id      text check (length(related_id) <= 64),
  dedupe_key      text not null unique check (length(dedupe_key) between 1 and 200),
  strike          boolean not null,
  provider        text check (length(provider) <= 32),        -- 'dictionary', 'stream', 'sightengine', 'staff'
  confidence      numeric(4,3) check (confidence between 0 and 1),
  details         jsonb not null default '{}'::jsonb,           -- never message text or images
  enforcement     text check (enforcement in ('message_rejected','photo_rejected','call_ended','suspended','none')),
  created_at      timestamptz not null default now(),
  reversed_at     timestamptz,
  reversed_by     uuid references identity.accounts (id),
  reversal_reason text check (length(reversal_reason) between 3 and 500),
  check ((reversed_at is null) = (reversed_by is null)),
  check ((reversed_at is null) = (reversal_reason is null))
);
create index if not exists events_user_idx on moderation.events (user_id, created_at desc);
create index if not exists events_source_idx on moderation.events (source, created_at desc);
create index if not exists events_created_idx on moderation.events (created_at desc);

-- Only the reversal columns may change after insert, and only once.
create or replace function moderation.events_guard() returns trigger
language plpgsql set search_path = '' as $$
begin
  if tg_op = 'DELETE' then
    raise exception 'moderation events cannot be deleted' using errcode = 'P0001';
  end if;
  if old.reversed_at is not null then
    raise exception 'moderation event already reversed' using errcode = 'P0001';
  end if;
  if (new.id, new.user_id, new.source, new.category, new.related_type, new.related_id, new.dedupe_key,
      new.strike, new.provider, new.confidence, new.details, new.enforcement, new.created_at)
     is distinct from
     (old.id, old.user_id, old.source, old.category, old.related_type, old.related_id, old.dedupe_key,
      old.strike, old.provider, old.confidence, old.details, old.enforcement, old.created_at) then
    raise exception 'moderation events are immutable except for reversal' using errcode = 'P0001';
  end if;
  return new;
end $$;
drop trigger if exists events_guard on moderation.events;
create trigger events_guard before update or delete on moderation.events
  for each row execute function moderation.events_guard();

create table if not exists moderation.user_strikes (
  user_id             uuid primary key references identity.accounts (id),
  active_strikes      integer not null default 0 check (active_strikes >= 0),
  total_events        integer not null default 0 check (total_events >= 0),
  last_event_at       timestamptz,
  suspended_at        timestamptz,                  -- set when strikes suspended the account
  suspension_event_id uuid references moderation.events (id),
  updated_at          timestamptz not null default now()
);
create index if not exists user_strikes_active_idx on moderation.user_strikes (active_strikes desc) where active_strikes > 0;

-- Prohibited words and phrases for chat. Server-only: clients never read it.
create table if not exists moderation.blocked_terms (
  id          uuid primary key default gen_random_uuid(),
  term        text not null check (length(term) between 2 and 80),
  match       text not null default 'word' check (match in ('word','phrase','strong')),
  category    text not null default 'abuse' check (category in ('sexual','abuse','hate','solicitation','violence','other')),
  enabled     boolean not null default true,
  created_at  timestamptz not null default now(),
  created_by  uuid references identity.accounts (id),
  unique (term, match)
);

-- Arrival photos: fingerprint of the re-encoded JPEG (metadata is stripped by
-- the re-encode), so re-uploading a rejected image is refused without a scan.
alter table hosting.arrival_photos add column if not exists content_sha256 text
  check (content_sha256 is null or content_sha256 ~ '^[0-9a-f]{64}$');
create index if not exists arrival_photos_sha_idx on hosting.arrival_photos (content_sha256) where content_sha256 is not null;

-- Moderation-triggered call ends are recorded as 'moderation_violation'
-- (staff enforcement keeps 'moderation'); end_reason is free text already.

-- Access: the API role only. Clients (anon/authenticated) get nothing.
alter table moderation.policy enable row level security;
alter table moderation.events enable row level security;
alter table moderation.user_strikes enable row level security;
alter table moderation.blocked_terms enable row level security;
revoke all on moderation.policy, moderation.events, moderation.user_strikes, moderation.blocked_terms from public, anon, authenticated;
grant select, update on moderation.policy to api_service, worker_service;
grant select, insert, update on moderation.events to api_service, worker_service;
grant select, insert, update on moderation.user_strikes to api_service, worker_service;
grant select, insert, update on moderation.blocked_terms to api_service, worker_service;
do $$
declare t text;
begin
  foreach t in array array['policy','events','user_strikes','blocked_terms'] loop
    execute format('drop policy if exists service_all on moderation.%I', t);
    execute format('create policy service_all on moderation.%I for all to api_service, worker_service using (true) with check (true)', t);
  end loop;
end $$;
