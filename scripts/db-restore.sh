#!/usr/bin/env bash
# Restore a nightly backup (infrastructure/backup) into a FRESH database.
#
#   scripts/db-restore.sh gs://dashuri-prod-db-backups/db/2026/12/04/<stamp>
#   scripts/db-restore.sh /path/to/folder/with/the/three/files
#
# The target must be a new Supabase project with every migration applied
# (scripts/prod-db-setup.sh does that). The restore refuses to run if the
# target already has sign-in accounts, so it can never overwrite a live
# database. In one transaction it empties the tables the backup covers
# (migrations seed some of them), loads the backed-up rows, and commits only
# if everything loaded.
#
# Target connection: TARGET_URL in the environment, or the script asks for a
# full postgresql:// line (hidden). Use the "postgres" user.
# Photo/video FILES in Supabase Storage are not in the backup, only their rows.
set -euo pipefail

SRC="${1:?usage: db-restore.sh <gs://…/stamp | local folder>}"
export PGCONNECT_TIMEOUT=20 PGCLIENTENCODING=UTF8
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

case "$SRC" in
  gs://*) gcloud storage cp "${SRC%/}/*.sql.gz" "$WORK/" >/dev/null ;;
  *) cp "$SRC"/*.sql.gz "$WORK/" ;;
esac
for f in app-data platform-data; do
  [ -s "$WORK/$f.sql.gz" ] || { echo "Missing $f.sql.gz in $SRC" >&2; exit 1; }
  gzip -t "$WORK/$f.sql.gz"
done

TARGET="${TARGET_URL:-}"
if [ -z "$TARGET" ]; then
  echo "Paste the TARGET database connection (postgresql://postgres…), then Enter (hidden):"
  read -r -s TARGET
  echo
fi
psql "$TARGET" -q -v ON_ERROR_STOP=1 -c "select 1" >/dev/null

USERS="$(psql "$TARGET" -At -v ON_ERROR_STOP=1 -c "select count(*) from auth.users")"
if [ "$USERS" != "0" ]; then
  echo "The target already has $USERS sign-in accounts. Restore only into a fresh project. Stopping." >&2
  exit 1
fi

# The target keeps its own migration history (its columns differ between
# hosted and local Supabase). It must already have every migration the backup
# was taken at, otherwise the tables would not match. Compared by NAME: some
# production migrations were applied with tool-generated version numbers.
gzip -dc "$WORK/app-data.sql.gz" \
  | awk -F'\t' '/^COPY supabase_migrations\.schema_migrations /{on=1; next} on && /^\\\.$/{on=0} on{print ($3 != "\\N" && $3 != "" ? $3 : $1)}' \
  | sort -u > "$WORK/backup-versions"
[ -s "$WORK/backup-versions" ] || { echo "The backup has no migration history. Stopping." >&2; exit 1; }
psql "$TARGET" -At -v ON_ERROR_STOP=1 -c "select coalesce(nullif(name, ''), version) from supabase_migrations.schema_migrations" \
  | sort -u > "$WORK/target-versions"
MISSING="$(comm -23 "$WORK/backup-versions" "$WORK/target-versions")"
if [ -n "$MISSING" ]; then
  echo "The target is missing migrations the backup has:" >&2
  echo "$MISSING" >&2
  echo "Apply them first (scripts/prod-db-setup.sh), then retry." >&2
  exit 1
fi

# Tables to empty first: every app table and the two storage tables
# (migrations seed buckets and reference data).
EMPTY_SQL="$(psql "$TARGET" -At -v ON_ERROR_STOP=1 <<'SQL'
select 'truncate ' || string_agg(format('%I.%I', n.nspname, c.relname), ', ') || ' cascade;'
from pg_class c join pg_namespace n on n.oid = c.relnamespace
where c.relkind in ('r', 'p') and not c.relispartition
  and n.nspname in ('audit','calls','chat','commerce','economy','finance','freecall','gifts',
                    'hosting','identity','ledger','moderation','notify','payouts','platform',
                    'reels','safety');
SQL
)"

{
  echo '\set ON_ERROR_STOP on'
  echo 'begin;'
  # Load rows without firing triggers or checking foreign keys mid-load.
  echo 'set local session_replication_role = replica;'
  echo "$EMPTY_SQL"
  echo 'delete from storage.objects;'
  echo 'delete from storage.buckets;'
  gzip -dc "$WORK/platform-data.sql.gz"
  # Everything except the migration-history rows (kept from the target).
  gzip -dc "$WORK/app-data.sql.gz" \
    | awk '/^COPY supabase_migrations\.schema_migrations /{skip=1; next} skip && /^\\\.$/{skip=0; next} !skip'
  echo 'commit;'
} | psql "$TARGET" -q -X -v ON_ERROR_STOP=1 >/dev/null

echo "Restored. Accounts now in the target:"
psql "$TARGET" -At -c "select count(*) from auth.users"
unset TARGET
