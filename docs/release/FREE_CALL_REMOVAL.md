# Free Call Card removal

Founder decision, 3 Dec 2026: "We don't need that free call feature. Remove it entirely." Every call is now paid.

## What was removed

| Area | Removed |
|---|---|
| Backend | `freecall` module (card, match, accept, routes), the app's own Play Integrity check, `FREE_CALL_ENABLED`, free-call settlement and host compensation, `PUT /v1/host/free-call-opt-in`, the free-call ledger template and economy rules, the `from_free_calls` and `free_call` history fields |
| Database | Migration `20261206000100_remove_free_call.sql`: drops schema `freecall`, `calls.is_free_call`, `calls.free_call_compensated` and `hosting.hosts.free_call_opt_in`. Adds back the ₹5/min minimum-rate check, with no free-call exemption (`not valid`, so old dev rows don't block it) |
| App | `packages/features/free_call`, the Discover banner, the host switch and settings, free-call labels in calls, history, summary and wallet, the Android Play Integrity dependency and the `play_cloud_project_number` manifest entry |
| API spec | The 4 `/v1/free-call/*` paths and their schemas |

Left as they were:
- **Historical ledger rows.** `free_call_compensation` stays allowed in the ledger check, and old economy rule versions are unchanged, so existing history stays valid. Production has no free-call rows; dev may have some.
- **History and finance documents.** The simulation, finance models and journey logs keep their free-call assumptions as a record.

## Compatibility with installed builds (≤ 0.1.0+13)

Testers on build 13 must not break when the new API ships:
- Call JSON keeps `is_free_call` (always `false`), and host status keeps `free_call_opt_in` (always `false`). Both are marked deprecated in the spec. Build 13 decodes them as required fields.
- Build 13's Discover reads `/v1/free-call/card`. It now gets a 404 and hides the banner, as it already does on any error.
- Build 13's host switch calls the removed opt-in endpoint. It gets a 404 and shows an error snack. Harmless.

## Production rollout (each step needs the founder's OK)

**Status, 3 Dec 2026:** steps 1–3 done (founder approved).
- 1: `FREE_CALL_ENABLED=false` on revision `dashuri-api-00006-bhr`.
- 2: revision `dashuri-api-00007-neh` (image `prod-13a1b76`) serving 100 %. Before the switch it was tested untrafficked under tag `nofree`.
- 3: `supabase/prod-fixes/20261203_history_and_free_call_removal.sql` applied as one transaction. It was first tested on the local stack, set to production's exact history. Production's migration history now matches the repo, and the free-call schema and columns are gone.
- 4 (app 0.1.0+14) is still to do.


1. **Optional, now:** set `FREE_CALL_ENABLED=false` on Cloud Run `dashuri-api`. This turns the feature off for build 13 testers before anything else ships.
2. Deploy the new API revision. It no longer reads the dropped columns.
3. Apply `20261206000100_remove_free_call.sql` to `dashuri-prod`, **by hand, after step 2 is serving**. Don't use `db push` or `prod-db-setup.sh` yet: production's migration history has 3 mismatched versions (see `BACKUPS_AND_ALERTS.md`).
4. Build and upload app 0.1.0+14.

Dev (`dashuri-dev`, revision 00048) still runs the old code. Redeploy it before migrating dev.

## Founder follow-ups

- **Privacy Policy v1.1** (website and legal site) still lists "a hashed device identifier, Google Play Integrity results" under device data. These were collected for the Free Call Card. Firebase phone sign-in still uses Play Integrity, so the wording stays accurate in part. Saying more than we collect is safe; tightening the text means a website redeploy and a new policy version.
- **Play Console Data safety:** "Device or other IDs" can drop "hashed device identifier" when the policy is updated. Keep the two in step.
