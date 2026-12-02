# Auth Phase 0 spikes (2 Dec 2026)

Dev-only experiments for docs/auth/GO_AUTH_PROPOSAL.md. **Nothing here is production code and nothing touched production or the hosted dev project.**

## What runs where

| Piece | Where | How |
|---|---|---|
| Supabase stack with all 29 repo migrations | local Docker, project `dashuri-auth-spike`, ports 573xx | `supabase start` in this folder; `psql … -f setup.sql` |
| Go-trusted signing key | `keys/` (git-ignored), public half only in `keys/signing_keys.json` | `supabase gen signing-key --algorithm ES256` |
| Realtime tests R01–R21 | Node 24, raw Phoenix websocket client | `node realtime_spike.mjs` → `results/realtime.json` |
| Key-scope probe R22–R24 | Node | `node key_scope_probe.mjs` → `results/key_scope.json` |
| Firebase Auth emulator | `firebase emulators:start --only auth --project demo-dashuri` (port 59099) | used by F01–F07 |
| Redis | `redis-server --port 56379 --save ""` | used by P02–P04 |
| Go prototype + tests F01–F10, P01–P15 | `go/` (separate module, does not touch `backend/`) | `cd go && go test -race -v ./...` → `results/go-tests.txt` |
| Android emulator | `Pixel_9_API_35` (Android 15), headless | booted; reached 10.0.2.2:59099 (Firebase emulator) and :57321 (Supabase) |

## Results

* Realtime trust: **21/21** (local stack). Key scope: **R22–R23 show the trusted key can mint `service_role`** (expected Supabase behaviour; see the proposal §11).
* Go: **25/25** with `-race` (10 Firebase, 15 Postgres/Redis).
* Existing backend auth packages (regression, unchanged code): 4 packages `ok`.

## Clean-up

`supabase stop` here, stop the Firebase emulator, `redis-cli -p 56379 shutdown nosave`, `adb emu kill`.
