-- App presence for call billing (production QA, 2 Dec 2026).
--
-- Each app in a call checks in every few seconds (POST
-- /v1/calls/{callId}/presence) with whether its camera is on. One row per
-- call and participant holds the latest check-in. Changes are also written to
-- calls.media_events as synthetic events (presence_lost / presence_ok /
-- video_published / video_unpublished, provider_event_id 'presence:…'), so
-- billing stays computed from the append-only event log.
-- backend/internal/modules/calls/presence.go.

create table if not exists calls.participant_presence (
  call_id       uuid not null references calls.calls (id),
  user_id       uuid not null references identity.accounts (id),
  last_seen_at  timestamptz not null,
  video_on      boolean not null,
  primary key (call_id, user_id)
);

alter table calls.participant_presence enable row level security;
revoke all on calls.participant_presence from public, anon, authenticated;
grant select, insert, update on calls.participant_presence to api_service, worker_service;
drop policy if exists service_all on calls.participant_presence;
create policy service_all on calls.participant_presence
  for all to api_service, worker_service using (true) with check (true);
