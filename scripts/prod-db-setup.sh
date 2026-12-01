#!/usr/bin/env bash
# One-time setup of the PRODUCTION Supabase database (dashuri-prod).
#
# 1. Asks (hidden) for the dashuri-prod database password and connects
#    through the Session pooler (a full postgresql:// line also works).
# 2. Applies every migration in supabase/migrations in order, once, recording
#    each in supabase_migrations.schema_migrations.
# 3. Gives the least-privilege role api_service a random password and LOGIN.
# 4. Stores the api_service connection URL in Secret Manager (dashuri-prod,
#    secret "database-url") and lets the Cloud Run runtime account read it.
#
# Nothing secret is printed. Safe to re-run: applied migrations are skipped,
# and a re-run rotates the api_service password (deploy afterwards).
set -euo pipefail

PROJECT="${PROJECT:-dashuri-prod}"
EXPECTED_REF="${EXPECTED_REF:-qrexseposyzqzjpyxslv}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"

export PGCONNECT_TIMEOUT=15 PGCLIENTENCODING=UTF8
# Just the database password (Supabase -> dashuri-prod -> Database ->
# Settings -> Reset database password). The script builds the Session
# pooler address itself. A whole postgresql:// line also works.
CONN=""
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
  case "$IN" in
    postgres*://*) CANDIDATES=("$IN") ;;
    *)
      ENC="$(IN="$IN" python3 -c 'import os,urllib.parse as u; print(u.quote(os.environ["IN"], safe=""))')"
      CANDIDATES=()
      for h in aws-1-ap-south-1 aws-0-ap-south-1; do
        CANDIDATES+=("postgresql://postgres.${EXPECTED_REF}:${ENC}@${h}.pooler.supabase.com:5432/postgres?sslmode=require")
      done
      ;;
  esac
  for c in "${CANDIDATES[@]}"; do
    if psql "$c" -q -v ON_ERROR_STOP=1 -c "select 1" >/dev/null 2>&1; then
      CONN="$c"
      break
    fi
  done
  [ -n "$CONN" ] && break
  echo "Could not sign in with that password. Check it (or reset it again in Supabase) and retry." >&2
done
unset IN ENC CANDIDATES
if [ -z "$CONN" ]; then
  echo "No working password after 3 tries. Stopping." >&2
  exit 1
fi
case "$CONN" in
  *"$EXPECTED_REF"*) ;;
  *) echo "That connection is not for dashuri-prod ($EXPECTED_REF). Stopping." >&2; exit 1 ;;
esac
echo "Connected."

psql "$CONN" -q -v ON_ERROR_STOP=1 <<'SQL'
create schema if not exists supabase_migrations;
create table if not exists supabase_migrations.schema_migrations (
  version text primary key, statements text[], name text);
SQL

applied=0
for f in "$ROOT"/supabase/migrations/*.sql; do
  base="$(basename "$f" .sql)"
  version="${base%%_*}"
  name="${base#*_}"
  done_already="$(psql "$CONN" -At -v ON_ERROR_STOP=1 -c \
    "select 1 from supabase_migrations.schema_migrations where version = '$version'")"
  if [ "$done_already" = "1" ]; then
    continue
  fi
  echo "apply $base"
  psql "$CONN" -q -v ON_ERROR_STOP=1 --single-transaction -f "$f" >/dev/null
  psql "$CONN" -q -v ON_ERROR_STOP=1 -c \
    "insert into supabase_migrations.schema_migrations (version, name) values ('$version', '$name')"
  applied=$((applied + 1))
done
echo "Migrations applied now: $applied"

PW="$(openssl rand -hex 24)"
printf "alter role api_service with login password '%s';\n" "$PW" | psql "$CONN" -q -v ON_ERROR_STOP=1
echo "api_service can log in."

URL="$(CONN="$CONN" PW="$PW" python3 - <<'PY'
import os, urllib.parse as u
c = u.urlsplit(os.environ["CONN"])
user = c.username or ""
ref = user.split(".", 1)[1] if "." in user else ""
new_user = "api_service" + ("." + ref if ref else "")
netloc = f"{new_user}:{u.quote(os.environ['PW'], safe='')}@{c.hostname}:{c.port or 5432}"
q = dict(u.parse_qsl(c.query))
q.setdefault("sslmode", "require")
print(u.urlunsplit(("postgres", netloc, c.path or "/postgres", u.urlencode(q), "")))
PY
)"
psql "$URL" -q -v ON_ERROR_STOP=1 -c "select 1" >/dev/null
echo "api_service login works through the pooler."

if gcloud secrets describe database-url --project "$PROJECT" >/dev/null 2>&1; then
  printf '%s' "$URL" | gcloud secrets versions add database-url --project "$PROJECT" --data-file=- >/dev/null
else
  printf '%s' "$URL" | gcloud secrets create database-url --project "$PROJECT" \
    --replication-policy=automatic --data-file=- >/dev/null
fi
NUM="$(gcloud projects describe "$PROJECT" --format='value(projectNumber)')"
gcloud secrets add-iam-policy-binding database-url --project "$PROJECT" \
  --member="serviceAccount:${NUM}-compute@developer.gserviceaccount.com" \
  --role=roles/secretmanager.secretAccessor >/dev/null
unset CONN PW URL
echo "Stored secret database-url in $PROJECT. Done."
