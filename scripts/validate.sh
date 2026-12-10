#!/usr/bin/env bash
# Every check CI should run. Fails on the first broken step.
set -euo pipefail
cd "$(dirname "$0")/.."

step() { echo; echo "== $* =="; }
# Locally a missing tool skips its checks; in CI (GitHub sets CI=true) it
# fails, so the money suite can never be skipped there unnoticed.
skip() { if [ -n "${CI:-}" ]; then echo "CI: $* (refusing to skip)" >&2; exit 1; fi; echo "(skipping: $*)"; }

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
  skip "migration validation and Go integration tests need initdb/pg_ctl on PATH"
fi

if command -v npm >/dev/null; then
  step "Admin console: types and tests"
  (cd apps/admin && { [ -d node_modules ] || npm ci --no-audit --no-fund; } && npx tsc -b && npx vitest run)
  step "Firebase SMS hook tests"
  (cd infrastructure/firebase-functions && node --test hook.test.js)
else
  skip "admin console and SMS hook tests need npm on PATH"
fi

echo; echo "All checks passed."
