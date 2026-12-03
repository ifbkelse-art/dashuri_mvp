#!/usr/bin/env bash
# Production alerts (Cloud Monitoring, dashuri-prod). Email only.
#
#   scripts/prod-alerts-setup.sh you@example.com
#
# Creates (or reuses, by display name):
#   - an email notification channel;
#   - uptime check "API /readyz" every 5 minutes from 3 regions;
#   - policy "Dashuri API is down": the check fails in more than one region;
#   - policy "Dashuri production errors": any ERROR log from the API (5xx
#     responses, failed jobs, webhook errors, panics), the backup job or Cloud
#     Scheduler; at most one email per 30 minutes.
#
# Cost (from May 2026): $0.10 a month per alert condition, so about $0.20 a
# month for both. Uptime checks and log-based metrics stay in the free tier.
set -euo pipefail

PROJECT="${PROJECT:-dashuri-prod}"
EMAIL="${1:?usage: prod-alerts-setup.sh <email>}"
HOST="${API_HOST:-dashuri-api-72063431127.asia-south1.run.app}"
API="https://monitoring.googleapis.com/v3/projects/${PROJECT}"
TOKEN="$(gcloud auth print-access-token)"

call() { # method path [json]
  local out code
  out="$(mktemp)"
  if [ $# -ge 3 ]; then
    code="$(curl -sS -o "$out" -w '%{http_code}' -X "$1" "$API/$2" \
      -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' --data "$3")"
  else
    code="$(curl -sS -o "$out" -w '%{http_code}' -X "$1" "$API/$2" -H "Authorization: Bearer $TOKEN")"
  fi
  if [ "${code:0:1}" != "2" ]; then
    echo "Monitoring API $1 $2 failed with HTTP $code:" >&2
    cat "$out" >&2
    rm -f "$out"
    exit 1
  fi
  cat "$out"
  rm -f "$out"
}

# find <collection> <displayName> -> resource name or empty
find_name() {
  call GET "$1?pageSize=200" | python3 -c '
import json, sys
want, key = sys.argv[1], sys.argv[2]
for item in json.load(sys.stdin).get(key, []):
    if item.get("displayName") == want:
        print(item["name"]); break
' "$2" "$3"
}

CHANNEL="$(find_name notificationChannels "Dashuri alerts email" notificationChannels)"
if [ -z "$CHANNEL" ]; then
  CHANNEL="$(call POST notificationChannels "$(python3 -c '
import json, sys
print(json.dumps({"type": "email", "displayName": "Dashuri alerts email",
                  "labels": {"email_address": sys.argv[1]}}))' "$EMAIL")" \
    | python3 -c 'import json,sys; print(json.load(sys.stdin)["name"])')"
fi
echo "channel: $CHANNEL"

CHECK="$(find_name uptimeCheckConfigs "API /readyz" uptimeCheckConfigs)"
if [ -z "$CHECK" ]; then
  CHECK="$(call POST uptimeCheckConfigs "$(python3 -c '
import json, sys
print(json.dumps({
  "displayName": "API /readyz",
  "monitoredResource": {"type": "uptime_url",
                        "labels": {"project_id": sys.argv[1], "host": sys.argv[2]}},
  "httpCheck": {"path": "/readyz", "port": 443, "useSsl": True, "validateSsl": True,
                "requestMethod": "GET",
                "acceptedResponseStatusCodes": [{"statusClass": "STATUS_CLASS_2XX"}]},
  "period": "300s", "timeout": "30s",
  "selectedRegions": ["ASIA_PACIFIC", "EUROPE", "USA_VIRGINIA"]}))' "$PROJECT" "$HOST")" \
    | python3 -c 'import json,sys; print(json.load(sys.stdin)["name"])')"
fi
CHECK_ID="${CHECK##*/}"
echo "uptime check: $CHECK_ID"

if [ -z "$(find_name alertPolicies "Dashuri API is down" alertPolicies)" ]; then
  call POST alertPolicies "$(python3 -c '
import json, sys
check_id, channel = sys.argv[1], sys.argv[2]
print(json.dumps({
  "displayName": "Dashuri API is down",
  "combiner": "OR",
  "documentation": {"mimeType": "text/markdown", "content":
    "The production API health check (/readyz) is failing from more than one region. "
    "Check Cloud Run dashuri-api in dashuri-prod and the Supabase dashuri-prod status."},
  "conditions": [{
    "displayName": "readyz failing in 2+ regions",
    "conditionThreshold": {
      "filter": "metric.type=\"monitoring.googleapis.com/uptime_check/check_passed\" "
                "AND metric.label.check_id=\"%s\" AND resource.type=\"uptime_url\"" % check_id,
      "aggregations": [{"alignmentPeriod": "1200s", "perSeriesAligner": "ALIGN_NEXT_OLDER",
                        "crossSeriesReducer": "REDUCE_COUNT_FALSE",
                        "groupByFields": ["resource.label.*"]}],
      "comparison": "COMPARISON_GT", "thresholdValue": 1, "duration": "60s",
      "trigger": {"count": 1}}}],
  "notificationChannels": [channel]}))' "$CHECK_ID" "$CHANNEL")" >/dev/null
  echo "policy created: Dashuri API is down"
fi

if [ -z "$(find_name alertPolicies "Dashuri production errors" alertPolicies)" ]; then
  call POST alertPolicies "$(python3 -c '
import json, sys
channel = sys.argv[1]
flt = ("severity>=ERROR AND ("
       "(resource.type=\"cloud_run_revision\" AND resource.labels.service_name=\"dashuri-api\") "
       "OR resource.type=\"cloud_run_job\" OR resource.type=\"cloud_scheduler_job\")")
print(json.dumps({
  "displayName": "Dashuri production errors",
  "combiner": "OR",
  "documentation": {"mimeType": "text/markdown", "content":
    "An ERROR was logged in production (API 5xx, failed job, webhook error, backup failure "
    "or a failed scheduler call). Open Logs Explorer in dashuri-prod with severity>=ERROR."},
  "conditions": [{"displayName": "ERROR log in API, jobs or scheduler",
                  "conditionMatchedLog": {"filter": flt}}],
  "alertStrategy": {"notificationRateLimit": {"period": "1800s"}, "autoClose": "1800s"},
  "notificationChannels": [channel]}))' "$CHANNEL")" >/dev/null
  echo "policy created: Dashuri production errors"
fi
echo "Alerts ready in $PROJECT."
