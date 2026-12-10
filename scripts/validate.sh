#!/usr/bin/env bash
# Every check CI should run. Fails on the first broken step.
set -euo pipefail
cd "$(dirname "$0")/.."

step() { echo; echo "== $* =="; }

step "Dart format";            melos run format:check
step "Static analysis";        dart analyze --fatal-infos apps packages tool
step "Dependency rules";       dart run tool/check_dependencies.dart
step "Dart & Flutter tests";   melos run test

step "Go format";              test -z "$(cd backend && gofmt -l .)" || { (cd backend && gofmt -l .); exit 1; }
step "Go vet";                 (cd backend && go vet ./...)
step "Go tests (race)";        (cd backend && go test -race -count=1 ./...)
step "Go build";               (cd backend && go build ./cmd/api ./cmd/worker)

if command -v initdb >/dev/null; then
  step "Database migrations";  ./scripts/validate-migrations.sh
  # The money suite: real Postgres, least-privilege api_service role
  # (refunds during calls, double refunds, UTR guard, Play/Razorpay credits).
  step "Go integration tests";  ./scripts/test-backend-integration.sh
else
  echo "(skipping migration validation and Go integration tests: initdb/pg_ctl not on PATH)"
fi

if command -v npm >/dev/null; then
  step "Admin console: types and tests"
  (cd apps/admin && { [ -d node_modules ] || npm ci --no-audit --no-fund; } && npx tsc -b && npx vitest run)
  step "Firebase SMS hook tests"
  (cd infrastructure/firebase-functions && node --test hook.test.js)
else
  echo "(skipping admin console and SMS hook tests: npm not on PATH)"
fi

echo; echo "All checks passed."
