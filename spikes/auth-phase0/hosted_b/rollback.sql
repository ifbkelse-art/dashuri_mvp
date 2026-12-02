-- Design B hosted-DEV check: rollback. Run AFTER the hook is disabled in the
-- dashboard (dropping the function while the hook points at it breaks ALL
-- dev sign-ins). Project aesecwotyjtmmrexogiy (dashuri-dev) ONLY.
drop function if exists public.b_spike_grant(uuid);
drop function if exists public.b_spike_revoke(uuid);
drop function if exists public.b_spike_access_token_hook(jsonb);
drop schema if exists b_spike cascade;
notify pgrst, 'reload schema';
-- Verification (expect 0 / 0 / 0):
select count(*) as functions_left from pg_proc where proname like 'b_spike%';
select count(*) as schema_left from pg_namespace where nspname = 'b_spike';
select count(*) as test_users_left from auth.users where email like '%@b-spike.dashuri.invalid';
