#!/usr/bin/env bash
# Store one PRODUCTION secret in Secret Manager (dashuri-prod) and let the
# Cloud Run runtime account read it. The value is typed hidden (or copied
# from dashuri-dev with --from-dev) and never printed.
#
#   scripts/prod-secret.sh supabase-secret-key          # sb_secret_… of dashuri-prod
#   scripts/prod-secret.sh stream-api-secret            # production Stream app secret
#   scripts/prod-secret.sh play-service-account --from-dev   # same Play verifier key
#
# Re-running adds a new version (the API reads :latest unless pinned).
set -euo pipefail

PROJECT="${PROJECT:-dashuri-prod}"
NAME="${1:?usage: prod-secret.sh <secret-name> [--from-dev]}"
case "$NAME" in
  *[!a-zA-Z0-9_-]*) echo "Secret names use letters, digits, - and _ only." >&2; exit 1 ;;
esac

if [ "${2:-}" = "--from-dev" ]; then
  VALUE="$(gcloud secrets versions access latest --secret "$NAME" --project dashuri-dev)"
else
  read -r -s -p "Value for $NAME (hidden): " VALUE
  echo
fi
if [ -z "$VALUE" ]; then
  echo "Empty value; nothing stored." >&2
  exit 1
fi

if gcloud secrets describe "$NAME" --project "$PROJECT" >/dev/null 2>&1; then
  printf '%s' "$VALUE" | gcloud secrets versions add "$NAME" --project "$PROJECT" --data-file=- >/dev/null
else
  printf '%s' "$VALUE" | gcloud secrets create "$NAME" --project "$PROJECT" \
    --replication-policy=automatic --data-file=- >/dev/null
fi
unset VALUE
NUM="$(gcloud projects describe "$PROJECT" --format='value(projectNumber)')"
gcloud secrets add-iam-policy-binding "$NAME" --project "$PROJECT" \
  --member="serviceAccount:${NUM}-compute@developer.gserviceaccount.com" \
  --role=roles/secretmanager.secretAccessor >/dev/null
echo "Stored $NAME in $PROJECT (runtime account can read it)."
