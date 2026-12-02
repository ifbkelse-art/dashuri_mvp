#!/usr/bin/env bash
# Android emulator auth E2E against HOSTED DEV (never production).
#
#   tool/e2e/run_auth_e2e.sh <e2e_dev.json> scenario [scenario …]
#
# e2e_dev.json = config/phone.json + the dev DASHURI_FIREBASE_* settings; keep
# it outside the repo. Start tool/e2e/host_helper.py first. Scenarios that
# need a database change in between (fresh registration, suspension) are
# prepared by the operator on the dev database — see GO_AUTH_PROPOSAL §12.6.
set -euo pipefail
cd "$(dirname "$0")/../.."
cfg="$1"; shift
serial="${E2E_SERIAL:-emulator-5554}"
[[ "$serial" == emulator-* ]] || { echo "emulator only"; exit 2; }
scenario_file="${E2E_SCENARIO_FILE:-/tmp/dashuri_e2e_scenario}"
for s in "$@"; do
  echo "$s" > "$scenario_file"
  echo "=== $s"
  adb -s "$serial" logcat -c
  # --keep-app-running: otherwise drive uninstalls the app (and its stored
  # session); we force-stop it instead, which is a real process restart.
  flutter drive -d "$serial" --keep-app-running --driver=test_driver/integration_test.dart \
    --target=integration_test/auth_e2e_test.dart \
    --dart-define-from-file="$cfg" 2>&1 \
    | grep -E "All tests passed|Some tests failed|Expected|Actual|timed out|still showing|EXCEPTION" || true
  adb -s "$serial" shell am force-stop com.bkenterprises.dashuri
  # The OS notification prompt is outside Flutter; answer it for later runs.
  adb -s "$serial" shell pm grant com.bkenterprises.dashuri android.permission.POST_NOTIFICATIONS 2>/dev/null || true
  logs="$(adb -s "$serial" logcat -d -s flutter:I | grep -E "E2E:" | sed -E 's/^.*E2E:/  E2E:/' || true)"
  echo "$logs"
  # Guard against a run in which no test body executed.
  if ! grep -q "E2E: scenario=${s%%:*}\$" <<<"$logs" || ! grep -q "E2E: PASS" <<<"$logs" \
     || adb -s "$serial" logcat -d -s flutter:I | grep -qE "Some tests failed|Test failed|EXCEPTION CAUGHT"; then
    echo "  RESULT $s: FAIL (scenario did not run to a PASS)"; failed=1
  else
    echo "  RESULT $s: ok"
  fi
done
exit "${failed:-0}"
