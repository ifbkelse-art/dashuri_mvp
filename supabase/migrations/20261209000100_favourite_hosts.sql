-- Saved (favourite) hosts and "they're online" alerts (founder, 9 Dec 2026).
--
-- A customer saves a host they liked talking to. When that host starts a new
-- online session, the customer gets one push ("someone you saved is online"),
-- at most once per host every 6 hours. The host is never told who saved
-- them. Blocks either way hide the host and stop alerts.

create table hosting.favourites (
  customer_id       uuid not null references identity.accounts (id),
  host_id           uuid not null references hosting.hosts (user_id),
  -- Alert when this host comes online.
  notify            boolean not null default true,
  created_at        timestamptz not null default now(),
  last_notified_at  timestamptz,
  primary key (customer_id, host_id),
  check (customer_id <> host_id)
);
create index on hosting.favourites (host_id) where notify;

alter table hosting.favourites enable row level security;
alter table hosting.favourites force row level security;
create policy service_all on hosting.favourites for all to api_service, worker_service using (true) with check (true);
grant select, insert, update, delete on hosting.favourites to api_service, worker_service;
revoke all on hosting.favourites from anon, authenticated;
