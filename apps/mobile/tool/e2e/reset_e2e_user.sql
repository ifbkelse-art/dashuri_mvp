-- HOSTED DEV ONLY (Supabase aesecwotyjtmmrexogiy). Removes the E2E
-- registration accounts (Firebase test numbers +91 99999 00001 / 00002) so
-- the next "register" scenario starts from a brand-new user. Touches only
-- rows of those numbers; refuses if a number owns anything beyond what a
-- fresh registration creates.
do $$
declare
  uid uuid;
  r record; n int; extra text;
begin
  for uid in select id from auth.users where phone in ('919999900001', '919999900002') loop
    extra := '';
    for r in
      select c.conrelid::regclass::text as t, a.attname as col
      from pg_constraint c
      join pg_attribute a on a.attrelid = c.conrelid and a.attnum = any (c.conkey)
      where c.contype = 'f'
        and c.confrelid in ('identity.accounts'::regclass, 'auth.users'::regclass)
    loop
      execute format('select count(*) from %s where %I = $1', r.t, r.col) into n using uid;
      if n > 0 and r.t not in ('auth.identities', 'auth.sessions', 'auth.refresh_tokens',
          'auth.mfa_factors', 'auth.one_time_tokens', 'identity.accounts',
          'identity.profiles', 'notify.devices') then
        extra := extra || r.t || ' ';
      end if;
    end loop;
    if extra <> '' then
      raise exception 'E2E user % owns unexpected data (%); not deleting', uid, extra;
    end if;
    delete from notify.devices where user_id = uid;
    delete from identity.profiles where user_id = uid;
    delete from identity.accounts where id = uid;
    delete from auth.users where id = uid;
  end loop;
end $$;
