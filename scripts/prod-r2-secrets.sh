#!/usr/bin/env bash
# Store the PRODUCTION R2 access key for Reels in Secret Manager
# (dashuri-prod) and let the API's runtime account read it. Both values are
# typed hidden, checked against the bucket, and never printed.
#
#   scripts/prod-r2-secrets.sh
#
# Create the token first: Cloudflare > R2 > Manage API Tokens > Create
# Account API token, permission "Object Read & Write", applied to the one
# bucket dashuri-reels-prod. Re-running adds a new version.
set -euo pipefail

PROJECT="${PROJECT:-dashuri-prod}"
ACCOUNT_ID="${R2_ACCOUNT_ID:-c85b040b17ef37926801f90dab5f8f82}"
BUCKET="${R2_BUCKET:-dashuri-reels-prod}"
RUNTIME="dashuri-api-runtime@${PROJECT}.iam.gserviceaccount.com"

hex() { [ "${#1}" -eq "$2" ] && case "$1" in *[!0-9a-f]*) false ;; *) true ;; esac; }

ask() { # variable-name length prompt
  local v
  while true; do
    echo
    echo "$3"
    read -r -s -p "Paste it here and press Enter (it stays hidden): " v || exit 1
    echo
    v="${v//[[:space:]]/}"
    if hex "$v" "$2"; then break; fi
    echo "Not that one: got ${#v} characters, need $2. Try again (Ctrl+C to quit)."
  done
  printf -v "$1" '%s' "$v"
}
ask KEY_ID 32 "STEP 1 of 2: on the Cloudflare page, copy 'Access Key ID' (the SHORT one)."
ask SECRET 64 "STEP 2 of 2: now copy 'Secret Access Key' (the LONG one)."

# Check the key against the bucket. The key goes to curl on stdin, so it
# never appears in the process list.
CODE="$(printf 'user = "%s:%s"\n' "$KEY_ID" "$SECRET" | curl -s -o /dev/null -w '%{http_code}' \
  --aws-sigv4 "aws:amz:auto:s3" -K - \
  -H "x-amz-content-sha256: e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" \
  "https://${ACCOUNT_ID}.r2.cloudflarestorage.com/${BUCKET}?list-type=2&max-keys=1")"
if [ "$CODE" != "200" ]; then
  echo "R2 refused the key for bucket ${BUCKET} (HTTP ${CODE}). Nothing stored." >&2
  exit 1
fi
echo "Key works for ${BUCKET}."

store() { # name value
  if gcloud secrets describe "$1" --project "$PROJECT" >/dev/null 2>&1; then
    printf '%s' "$2" | gcloud secrets versions add "$1" --project "$PROJECT" --data-file=- >/dev/null
  else
    printf '%s' "$2" | gcloud secrets create "$1" --project "$PROJECT" \
      --replication-policy=automatic --data-file=- >/dev/null
  fi
  gcloud secrets add-iam-policy-binding "$1" --project "$PROJECT" \
    --member="serviceAccount:${RUNTIME}" --role=roles/secretmanager.secretAccessor >/dev/null
  echo "Stored $1."
}
store r2-access-key-id "$KEY_ID"
store r2-secret-access-key "$SECRET"
unset KEY_ID SECRET
echo "Done."
