#!/usr/bin/env bash
# Dashuri Admin: makes the owner's one-time setup link (8 Dec 2026).
#
# The link is printed here, in YOUR terminal only. Only the SHA-256 hash of
# its token is written to a file; Claude reads that hash and creates the
# owner row with staff.create_member(…, '<hash>', …). Nobody else ever sees
# the token. The link works once, for 72 hours.
#
#   scripts/staff-owner-invite.sh [origin] [hash-file]
set -euo pipefail
ORIGIN="${1:-https://dashuri-admin.web.app}"
OUT="${2:-$HOME/Desktop/play-support/staff-owner-setup.hash}"
token="$(openssl rand -base64 32 | tr '+/' '-_' | tr -d '=\n')"
printf '%s' "$token" | shasum -a 256 | cut -d' ' -f1 > "$OUT"
echo
echo "Your Dashuri Admin setup link (open it yourself; do not send it to anyone):"
echo
echo "  $ORIGIN/setup#token=$token"
echo
echo "Hash for the database written to: $OUT"
