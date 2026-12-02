-- Database security fixes from the Supabase security advisor (#12, 1 Dec 2026).

-- 1. Pin search_path on our trigger functions so a role that can create
--    objects in another schema cannot shadow what they call. Every body uses
--    schema-qualified tables and only built-ins (pg_catalog is always
--    searched first), so an empty search_path is safe.
alter function platform.forbid_mutation()               set search_path = '';
alter function platform.touch_updated_at()              set search_path = '';
alter function ledger.apply_posting()                   set search_path = '';
alter function ledger.assert_entry_balanced()           set search_path = '';
alter function hosting.sync_online_session()            set search_path = '';
alter function finance.webhook_payload_immutable()      set search_path = '';
alter function commerce.alt_report_request_immutable()  set search_path = '';

-- 2. public.rls_auto_enable() is Supabase's "auto-enable RLS" event-trigger
--    function (hosted only, not created by our migrations). It is SECURITY
--    DEFINER and was executable by anon/authenticated through the REST RPC
--    endpoint. The event trigger does not need those grants.
do $$
begin
  if to_regprocedure('public.rls_auto_enable()') is not null then
    revoke execute on function public.rls_auto_enable() from public, anon, authenticated;
  end if;
end $$;

-- 3. identity.sms_daily_allowance is reached only through the SECURITY
--    DEFINER function identity.take_sms_allowance. Say so explicitly: no
--    role reads or writes the table directly.
drop policy if exists no_direct_access on identity.sms_daily_allowance;
create policy no_direct_access on identity.sms_daily_allowance
  as restrictive for all to public using (false) with check (false);
