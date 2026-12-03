#!/usr/bin/env bash
# One-time (founder runs it): create the READ-ONLY database role the nightly
# backup job uses, and store its connection URL in Secret Manager.
#
#   scripts/prod-backup-role.sh
#
# 1. Asks (hidden) for the dashuri-prod database password, as prod-db-setup.sh does.
# 2. Creates role backup_reader: LOGIN, read-only (pg_read_all_data), reads past
#    row-level security so the dump is complete, at most 2 connections.
#    It cannot write, change or delete anything.
# 3. Gives it a random password and stores its Session-pooler URL as secret
#    "backup-database-url" in dashuri-prod, readable only by the backup job's
#    service account.
# Nothing secret is printed. Re-running rotates the backup_reader password.
set -euo pipefail

PROJECT="${PROJECT:-dashuri-prod}"
EXPECTED_REF="${EXPECTED_REF:-qrexseposyzqzjpyxslv}"
BACKUP_SA="dashuri-db-backup@${PROJECT}.iam.gserviceaccount.com"
SECRET="backup-database-url"
export PGCONNECT_TIMEOUT=15 PGCLIENTENCODING=UTF8

if ! gcloud iam service-accounts describe "$BACKUP_SA" --project "$PROJECT" >/dev/null 2>&1; then
  echo "The backup service account does not exist yet. Ask Claude to run the backup deploy first." >&2
  exit 1
fi

CONN=""
HOST=""
for attempt in 1 2 3; do
  echo "Type or paste the dashuri-prod DATABASE PASSWORD, then press Enter."
  echo "(Nothing is shown while you type.)"
  read -r -s IN || true
  echo
  IN="$(printf '%s' "$IN" | tr -d '\r\n' | sed -e 's/\x1b\[20[01]~//g')"
  if [ -z "$IN" ]; then
    echo "Got nothing. Click in this window, paste with Cmd+V, then Enter." >&2
    continue
  fi
  ENC="$(IN="$IN" python3 -c 'import os,urllib.parse as u; print(u.quote(os.environ["IN"], safe=""))')"
  for h in aws-1-ap-south-1 aws-0-ap-south-1; do
    c="postgresql://postgres.${EXPECTED_REF}:${ENC}@${h}.pooler.supabase.com:5432/postgres?sslmode=require"
    if psql "$c" -q -v ON_ERROR_STOP=1 -c "select 1" >/dev/null 2>&1; then
      CONN="$c"; HOST="$h"; break
    fi
  done
  [ -n "$CONN" ] && break
  echo "Could not sign in with that password. Check it (or reset it in Supabase) and retry." >&2
done
unset IN ENC
if [ -z "$CONN" ]; then
  echo "No working password after 3 tries. Stopping." >&2
  exit 1
fi
echo "Connected."

PW="$(python3 -c 'import secrets; print(secrets.token_urlsafe(32))')"
export PW
psql "$CONN" -q -v ON_ERROR_STOP=1 >/dev/null <<'SQL'
\getenv pw PW
select set_config('backup.pw', :'pw', false);
do $$
begin
  if not exists (select 1 from pg_roles where rolname = 'backup_reader') then
    execute format('create role backup_reader login bypassrls connection limit 2 password %L',
                   current_setting('backup.pw'));
  else
    execute format('alter role backup_reader login bypassrls connection limit 2 password %L',
                   current_setting('backup.pw'));
  end if;
end $$;
grant pg_read_all_data to backup_reader;
SQL

URL="postgresql://backup_reader.${EXPECTED_REF}:${PW}@${HOST}.pooler.supabase.com:5432/postgres?sslmode=require"
unset PW CONN
if ! psql "$URL" -q -At -v ON_ERROR_STOP=1 -c "select count(*) >= 0 from auth.users" >/dev/null 2>&1; then
  echo "The new role could not sign in or read. Nothing stored." >&2
  exit 1
fi

if gcloud secrets describe "$SECRET" --project "$PROJECT" >/dev/null 2>&1; then
  printf '%s' "$URL" | gcloud secrets versions add "$SECRET" --project "$PROJECT" --data-file=- >/dev/null
else
  printf '%s' "$URL" | gcloud secrets create "$SECRET" --project "$PROJECT" \
    --replication-policy=automatic --data-file=- >/dev/null
fi
unset URL
gcloud secrets add-iam-policy-binding "$SECRET" --project "$PROJECT" \
  --member="serviceAccount:${BACKUP_SA}" --role=roles/secretmanager.secretAccessor >/dev/null
echo "Done: backup_reader created (read-only) and $SECRET stored. Tell Claude to continue."
