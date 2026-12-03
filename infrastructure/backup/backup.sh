#!/bin/sh
# Nightly logical backup of the Dashuri database, run as a Cloud Run job.
#
# Writes three gzip files under gs://$BUCKET/db/YYYY/MM/DD/<stamp>/:
#   schema.sql.gz         app schemas, schema only (reference; restore uses migrations)
#   app-data.sql.gz       data of every app schema + supabase_migrations
#   platform-data.sql.gz  auth.users, auth.identities, storage.buckets, storage.objects
#
# Restore: scripts/db-restore.sh (fresh Supabase project + migrations, then data).
# Photo/video FILES in Supabase Storage are not included, only their rows.
#
# Env: DATABASE_URL (read-only backup role), BUCKET.
# The job's service account may only CREATE objects in the bucket (no read,
# overwrite or delete); old backups expire through the bucket's lifecycle rule.
set -eu
set -o pipefail

log() { # severity message
  printf '{"severity":"%s","message":"%s"}\n' "$1" "$2"
}
fail() { log ERROR "db backup failed: $1"; exit 1; }

[ -n "${DATABASE_URL:-}" ] || fail "DATABASE_URL not set"
[ -n "${BUCKET:-}${OUTPUT_DIR:-}" ] || fail "BUCKET not set"

APP_SCHEMAS="audit calls chat commerce economy finance freecall gifts hosting identity ledger moderation notify payouts platform reels safety"
STAMP="$(date -u +%Y-%m-%dT%H%M%SZ)"
PREFIX="db/$(date -u +%Y/%m/%d)/$STAMP"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
export PGCONNECT_TIMEOUT=20 PGAPPNAME=dashuri-backup

NS=""
for s in $APP_SCHEMAS; do NS="$NS -n $s"; done

# shellcheck disable=SC2086
pg_dump "$DATABASE_URL" --schema-only --no-owner --no-privileges $NS \
  | gzip -9 > "$WORK/schema.sql.gz" || fail "schema dump"
# shellcheck disable=SC2086
pg_dump "$DATABASE_URL" --data-only $NS -n supabase_migrations \
  | gzip -9 > "$WORK/app-data.sql.gz" || fail "app data dump"
pg_dump "$DATABASE_URL" --data-only \
  -t auth.users -t auth.identities -t storage.buckets -t storage.objects \
  | gzip -9 > "$WORK/platform-data.sql.gz" || fail "platform data dump"

# Sanity: every file decompresses, and the data files hold the key tables.
for f in schema app-data platform-data; do
  gzip -t "$WORK/$f.sql.gz" || fail "$f.sql.gz is corrupt"
done
gzip -dc "$WORK/app-data.sql.gz" | grep -c '^COPY supabase_migrations.schema_migrations' >/dev/null \
  || fail "app data has no migration history"
gzip -dc "$WORK/platform-data.sql.gz" | grep -c '^COPY auth.users' >/dev/null \
  || fail "platform data has no auth.users"

# Local test mode: copy the files to OUTPUT_DIR instead of uploading.
if [ -n "${OUTPUT_DIR:-}" ]; then
  mkdir -p "$OUTPUT_DIR/$PREFIX"
  cp "$WORK"/*.sql.gz "$OUTPUT_DIR/$PREFIX/"
  log INFO "db backup ok (local): $OUTPUT_DIR/$PREFIX"
  exit 0
fi

# Upload with the job's own identity (metadata server), MD5-checked by GCS.
TOKEN="$(curl -fsS -H 'Metadata-Flavor: Google' \
  'http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/token' \
  | sed -E 's/.*"access_token":"([^"]+)".*/\1/')" || fail "no access token"
[ -n "$TOKEN" ] || fail "empty access token"

TOTAL=0
for f in schema app-data platform-data; do
  file="$WORK/$f.sql.gz"
  md5="$(openssl dgst -md5 -binary "$file" | openssl base64)"
  size="$(wc -c < "$file" | tr -d ' ')"
  TOTAL=$((TOTAL + size))
  code="$(curl -sS -o "$WORK/upload.out" -w '%{http_code}' -X PUT \
    -H "Authorization: Bearer $TOKEN" \
    -H "Content-MD5: $md5" \
    -H 'Content-Type: application/gzip' \
    -H 'x-goog-if-generation-match: 0' \
    --data-binary "@$file" \
    "https://storage.googleapis.com/$BUCKET/$PREFIX/$f.sql.gz")" || fail "upload $f"
  [ "$code" = "200" ] || fail "upload $f returned HTTP $code"
done

log INFO "db backup ok: gs://$BUCKET/$PREFIX ($TOTAL bytes)"
