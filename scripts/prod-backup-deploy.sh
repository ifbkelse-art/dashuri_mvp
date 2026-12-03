#!/usr/bin/env bash
# Nightly production database backup: Google Cloud side.
#
#   scripts/prod-backup-deploy.sh infra   # service account, bucket, image
#   (founder) scripts/prod-backup-role.sh  # read-only DB role + secret
#   scripts/prod-backup-deploy.sh job     # Cloud Run job, nightly schedule, first run
#
# Costs (Dec 2026): bucket storage of ~30 small dumps, one Cloud Build per
# image, a Cloud Run job for well under a minute a day and the third Cloud
# Scheduler job on the billing account (3 are free): a few rupees a month.
#
# Safety: the job's account may only CREATE objects (no read, overwrite or
# delete); dumps older than 30 days expire; public access is blocked.
set -euo pipefail

PROJECT="${PROJECT:-dashuri-prod}"
REGION="asia-south1"
BUCKET="${PROJECT}-db-backups"
SA_NAME="dashuri-db-backup"
SA="${SA_NAME}@${PROJECT}.iam.gserviceaccount.com"
SCHEDULER_SA="dashuri-scheduler@${PROJECT}.iam.gserviceaccount.com"
JOB="dashuri-db-backup"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
# Tag = content hash of the job's files, so infra and job phases agree.
TAG="$(cat "$ROOT/infrastructure/backup/Dockerfile" "$ROOT/infrastructure/backup/backup.sh" | shasum -a 256 | cut -c1-12)"
IMAGE="${REGION}-docker.pkg.dev/${PROJECT}/dashuri/db-backup:${TAG}"

infra() {
  if ! gcloud iam service-accounts describe "$SA" --project "$PROJECT" >/dev/null 2>&1; then
    gcloud iam service-accounts create "$SA_NAME" --project "$PROJECT" \
      --display-name "Nightly DB backup (write-only to the backup bucket)"
  fi

  if ! gcloud storage buckets describe "gs://$BUCKET" >/dev/null 2>&1; then
    gcloud storage buckets create "gs://$BUCKET" --project "$PROJECT" \
      --location "$REGION" --uniform-bucket-level-access \
      --public-access-prevention --soft-delete-duration 0
  fi
  local lc
  lc="$(mktemp)"
  echo '{"rule":[{"action":{"type":"Delete"},"condition":{"age":30}}]}' > "$lc"
  gcloud storage buckets update "gs://$BUCKET" --lifecycle-file "$lc" >/dev/null
  rm -f "$lc"
  gcloud storage buckets add-iam-policy-binding "gs://$BUCKET" \
    --member "serviceAccount:$SA" --role roles/storage.objectCreator >/dev/null

  gcloud builds submit "$ROOT/infrastructure/backup" --project "$PROJECT" \
    --region "$REGION" --tag "$IMAGE"
  echo "infra ready: $SA, gs://$BUCKET, $IMAGE"
  echo "Next: the founder runs scripts/prod-backup-role.sh"
}

job() {
  gcloud secrets describe backup-database-url --project "$PROJECT" >/dev/null 2>&1 || {
    echo "Secret backup-database-url missing: run scripts/prod-backup-role.sh first." >&2; exit 1; }
  gcloud run jobs deploy "$JOB" --project "$PROJECT" --region "$REGION" \
    --image "$IMAGE" --service-account "$SA" \
    --set-secrets DATABASE_URL=backup-database-url:latest \
    --set-env-vars BUCKET="$BUCKET" \
    --cpu 1 --memory 512Mi --tasks 1 --max-retries 1 --task-timeout 900s

  gcloud run jobs add-iam-policy-binding "$JOB" --project "$PROJECT" --region "$REGION" \
    --member "serviceAccount:$SCHEDULER_SA" --role roles/run.invoker >/dev/null

  local uri="https://run.googleapis.com/v2/projects/${PROJECT}/locations/${REGION}/jobs/${JOB}:run"
  # 21:30 UTC = 03:00 IST, the quietest hour.
  if gcloud scheduler jobs describe "${JOB}-nightly" --project "$PROJECT" --location "$REGION" >/dev/null 2>&1; then
    gcloud scheduler jobs update http "${JOB}-nightly" --project "$PROJECT" --location "$REGION" \
      --schedule "30 21 * * *" --time-zone UTC --uri "$uri" --http-method POST \
      --oauth-service-account-email "$SCHEDULER_SA" >/dev/null
  else
    gcloud scheduler jobs create http "${JOB}-nightly" --project "$PROJECT" --location "$REGION" \
      --schedule "30 21 * * *" --time-zone UTC --uri "$uri" --http-method POST \
      --oauth-service-account-email "$SCHEDULER_SA" >/dev/null
  fi

  gcloud run jobs execute "$JOB" --project "$PROJECT" --region "$REGION" --wait
  echo "Backups in gs://$BUCKET:"
  gcloud storage ls -r "gs://$BUCKET/db/**" | tail -3
}

case "${1:-}" in
  infra) infra ;;
  job) job ;;
  *) echo "usage: prod-backup-deploy.sh infra|job" >&2; exit 1 ;;
esac
