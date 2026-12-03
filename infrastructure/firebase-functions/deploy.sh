#!/usr/bin/env bash
# Deploys the "before SMS sent" blocking function (checklist #17) with gcloud
# and registers it with Identity Platform. Uses gcloud's login, not the
# Firebase CLI. Usage: ./deploy.sh <project> <api-url>
#   ./deploy.sh dashuri-dev https://dashuri-api-n5foxjcqja-el.a.run.app
# The API must already have SMS_HOOK_AUDIENCE=<api-url> and
# SMS_HOOK_SERVICE_ACCOUNT=dashuri-sms-hook@<project>.iam.gserviceaccount.com.
# Deploy only: NO_REGISTER=1. Register only: REGISTER_ONLY=1. Unregister: UNREGISTER=1.
set -euo pipefail
PROJECT=${1:?project}
API_URL=${2:?api url}
REGION=asia-south1
SA=dashuri-sms-hook@${PROJECT}.iam.gserviceaccount.com
cd "$(dirname "$0")"

config_patch() { # $1 = JSON body
  curl -sS -X PATCH \
    -H "Authorization: Bearer $(gcloud auth print-access-token)" \
    -H "x-goog-user-project: ${PROJECT}" -H "Content-Type: application/json" \
    "https://identitytoolkit.googleapis.com/admin/v2/projects/${PROJECT}/config?updateMask=blockingFunctions.triggers" \
    -d "$1"
}

if [[ "${UNREGISTER:-}" == 1 ]]; then
  config_patch '{"blockingFunctions":{"triggers":{}}}'
  exit 0
fi

if [[ "${REGISTER_ONLY:-}" != 1 ]]; then
  # What the Firebase CLI would set: project ids for firebase-admin and the
  # function's params (firebase-functions reads them from the environment).
  gcloud functions deploy beforesmssent --project "$PROJECT" --region "$REGION" \
    --gen2 --runtime nodejs22 --entry-point beforesmssent --source . \
    --trigger-http --allow-unauthenticated \
    --service-account "$SA" --memory 256Mi --timeout 7s \
    --min-instances 0 --max-instances 10 \
    --set-env-vars "GCLOUD_PROJECT=${PROJECT},FIREBASE_CONFIG={\"projectId\":\"${PROJECT}\"},DASHURI_API_URL=${API_URL},SMS_HOOK_SERVICE_ACCOUNT=${SA}"
fi

[[ "${NO_REGISTER:-}" == 1 ]] && exit 0
URI=$(gcloud functions describe beforesmssent --project "$PROJECT" --region "$REGION" --gen2 --format='value(serviceConfig.uri)')
echo "function: $URI"
config_patch "{\"blockingFunctions\":{\"triggers\":{\"beforeSendSms\":{\"functionUri\":\"${URI}\"}}}}"
