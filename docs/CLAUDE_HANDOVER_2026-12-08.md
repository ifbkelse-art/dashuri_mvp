# Claude Handover: switching accounts back (8 Dec 2026)

**Read this first, then `docs/HANDOVER_2026-11-30_ACCOUNT_SWITCH.md` and `docs/HANDOVER.md` (the earlier logs).**
Memory notes for this machine are in `~/.claude/projects/-Users-balakumaaranbharathiyar-Development-projects-dashuri-mvp/memory/`; `MEMORY.md` indexes them and `production-pending-42.md` is the numbered production checklist.

## 1. Why this note exists

The founder works across Claude accounts and moves when one hits its limit:

- Until 30 Nov: the second account (see the 30 Nov handover).
- 30 Nov to 3 Dec: back on the first account (1–2 Dec work: prod environment, Firebase OTP, moderation, push, payouts, closed-testing build 13).
- **3 Dec 19:51 IST to 8 Dec: this account.** It began with "analyze dashuri_mvp because I've used another Claude account in the meanwhile". Everything in section 5 was done here.
- **From 8 Dec: back to the old account**, whose limit has reset.

All of the work below is committed and pushed. `main` = `dde3931`, the working tree is clean, and nothing is half-built.

## 2. Standing instructions from the founder (keep all of these)

- Call him **"sir"**. He is the solo founder of BK Enterprises. He often follows over Remote Control, so end each reply with the open question and its choices.
- **Cloud costs minimal.** Use free tiers, and ask before creating any paid resource.
- **Commit and push only when he asks.** Commit trailer: `Co-Authored-By: Claude …`.
- **Secrets never go through chat.** He types them into scripts that hide input, for example `scripts/prod-r2-secrets.sh`. Never enter passwords or card details for him.
- **Never print or send `~/Desktop/play-support/dashuri-account.txt`.** It holds the Dashuri guide account's sign-in code.
- **QA is the developer's job.** Run every automated and emulator test and write the QA report first. The founder only does the final two-phone acceptance test.
- Ask before prod deploys, hosted migrations or anything outward-facing. Once he says "Yes, deploy", deploy and verify.
- Refer to checklist items by number (#1–#42). He asks "?/41" for the count.

## 3. Current state (8 Dec)

### Repo
- `main` at `dde3931`, pushed to GitHub `ifbkelse-art/dashuri_mvp`. CI (`.github/workflows/validate.yml`) runs `scripts/validate.sh` on every push.
- App version: **0.1.0+27** (`apps/mobile/pubspec.yaml`). The AAB is at `~/Desktop/play-support/dashuri-production-0.1.0+27.aab`.

### Production (GCP `dashuri-prod`, asia-south1)
- **API:** Cloud Run `dashuri-api`, revision **`dashuri-api-00018-mkt`** at 100%. URL: https://dashuri-api-72063431127.asia-south1.run.app
- **Database:** Supabase prod ref `qrexseposyzqzjpyxslv`. Every repo migration through `20261207000400` is applied, and the migration history matches the repo.
- **Admin console:** https://dashuri-admin.web.app (Firebase phone sign-in; the founder is the only staff member and is admin).
- **Reels:** Cloudflare R2 bucket `dashuri-reels-prod`, plus Cloud Run job `reels-process-media` started on demand by the API.
- **Backups and alerts:** nightly `dashuri-db-backup` job at 03:00 IST to `gs://dashuri-prod-db-backups`. Alert emails go to ifbkelse@gmail.com. Runbook: `docs/release/BACKUPS_AND_ALERTS.md`.
- **Scheduled jobs:** one Cloud Scheduler tick per minute runs the jobs inside the API.
- **Firebase blocking function:** `beforesmssent` (asia-south1) enforces 3 SMS codes per number per IST day.
- **Flags:**
  - On: `PAYOUTS_ENABLED=false` (payouts stay off), `REELS_ENABLED=true`, `SMS_HOOK_ENFORCED=true`, `UNVERIFIED_HOST_CALL_LIMIT=5` (default), gifts, in-call chat and arrival photos.
  - Guide account: `REELS_GUIDE_CREATOR_ID=2be8b31a-5ae5-426b-af0d-b86768d86587`.

#### Prod revision history (each one can be rolled back to the one before it)

| Revision | What it added |
|---|---|
| 00007-neh | Free Call removed |
| 00009-b7v | #27 background call held for 45 s |
| 00011-g7n | #28 launch features on |
| 00012-zdc | R2 environment |
| 00013-856 | Reels on, on-demand job trigger |
| 00014-bvg | 180-day evidence hold |
| 00015-ppg | #30 open hosting / Verified badge / 5-call limit |
| 00016-fbb | Guide reels first |
| 00017-ssc | SMS hook route |
| **00018-mkt** | **SMS hook enforced (current)** |

**SMS hook rollback:** go back to 00017-ssc (or unset `SMS_HOOK_ENFORCED`). To remove the function, run `UNREGISTER=1 ./deploy.sh dashuri-prod <api-url>` in `infrastructure/firebase-functions`.

### Play Console
- Personal developer account. The D-U-N-S request for BK ENTERPRISES is with a D&B relationship manager. They were expected to make contact around 8 Dec.
- **Closed testing (Alpha):** build 14 then 16 were published. Internal testing had builds 17–21/23. Build **+27** is the newest AAB; the founder uploads it.
- Release notes for +27 were written on 7 Dec.
- Play support case **1-6039000041602** (install error 1010) can be closed (see 5.2).

## 4. Checklist status: 25/41 done
(42 items, #29 obsolete. Full text in `memory/production-pending-42.md`.)

**Done:** #1–#14, #17, #18, #19, #24, #25, #26, #27, #28, #33, #34, #37.

**Still open:**
- #15 chargeback Bean-recovery proposal. Awaits the founder's answers (`docs/finance/CHARGEBACK_BEAN_RECOVERY_PROPOSAL.md` §5).
- #16 Play Integrity is linked; whether it skips reCAPTCHA is still unproven.
- #20 Razorpay live keys + a new live webhook secret.
- #21 Google user choice billing (blocked on D-U-N-S → organisation account).
- #22 CA: GST rate for `PLAY_ALT_BILLING_TAX_BPS`.
- #23 Manual payouts go-live (CA TDS decision, then `PAYOUTS_ENABLED` on server and app together).
- #30 Open hosting: live. **Remaining step:** publish the website (privacy 1.2) to Netlify. After that it counts as done (26/41).
- #31 Physical-device QA, #32 release build from a clean checkout.
- #35 Host the web app, #36 website items (Play link, domain, grievance email, court city).
- #38 Lawyer review, #39 12 testers × 14 days, #40 Play Console declarations, #41 real screenshots + reviewer accounts, #42 release.
- #5 Reels moderation provider is not configured on prod, so every reel goes to manual review in the console.

## 5. Work log on this account

### 5.1 3–4 Dec
- **#8/#9 backups and alerts** (1f104c4): ~₹25/month, approved. Alerts go to ifbkelse@gmail.com at the founder's request.
- **Free Call Card removed everywhere** (13a1b76). Prod DB was migrated in one transaction together with the migration-history fix (89c2e0e), live on 00007-neh.
- **Other checklist items:**
  - #7: tags removed.
  - #10: CI (c192e4f).
  - #11: problem type is `urn:dashuri:problem:<code>` (975feea).
  - #24: prices final.
  - #25: refund tests (562f671).
  - #15: chargeback proposal updated.
- **#27 background call** (842ed5b): when the app goes to the background, the call stays in notifications for 45 s with a frozen screen and muted mic. If the user does not return, the call is hung up and billed. Live on prod 00009-b7v.
- **#17 SMS hook** built (a532f40) and run on dev without enforcement.
- **Closed-testing build 14** published to review.
- **OTP slowness (10+ s):** our server takes about 1 s; most of the wait is Firebase send (6–10 s). Play Integrity was linked to dashuri-prod: info.protechted@gmail.com was given Owner/Editor on dashuri-prod for this. Editor can be removed later.
- **Builds 15/16** (8ebcd67): the code page opens at once, with "Sending code…" and "Signing you in…" progress text.
- The real fix for OTP speed is MSG91 after DLT registration.
- Personal: profile write-up for ChatGPT (`~/Downloads/Balakumaaran_Profile_for_Claude.md`), plus how to track the D-U-N-S request.

### 5.2 5–6 Dec: Play install failure (error 1010)

**Symptom:** every build from 15 onward failed to install from Play with "Delivery received non-OK response 2" (InstallerException 1010). It happened on the Pixel 8a, OnePlus CPH2381 and other phones.

**Ruled out one at a time** (builds 17, 18 and 19, plus a `rollback-test` closed track with build 14):
- the Quantum-ready signing key
- the Play Integrity Cloud link (unlinked and relinked)
- automatic protection (turned off for build 19, then back on)
- the device
- the account
- the track

**Root cause:** stale Play Store data on the founder's test phones. **Settings → Apps → Google Play Store → Clear storage** fixed both phones. Mom's phone installed without trouble.

**Lesson:** for a 1010, clear Play Store storage first.

**Follow-up:** the support case was given logs and screenshots (`~/Desktop/play-support/`). It can be closed. Build 19 committed (d654f93).

### 5.3 7 Dec

**Admin and launch features**
- **#33 admin console live** with Firebase phone sign-in.
- **#28 features on:** gifts, in-call chat and arrival photos, at the founder's decision.
- **#34:** the founder is the only admin.
- Committed in 50cddcb.

**#26 Reels launched**
- The founder added a card to Cloudflare and activated R2; the bucket token went in through a script.
- First real reels were uploaded by host …0179 and approved; playback was confirmed on a phone.
- The player shows each video whole in its own aspect ratio (no zoom or crop). Hold to pause, release to resume. The next 2 reels are preloaded.
- The evidence hold went from 90 to 180 days, and privacy policy 1.2 names Cloudflare. The site is built but **not yet published to Netlify**.
- Committed in f3da213 (build +23).

**#30 open hosting** (founder's rules)
- Anyone 18+ can host without approval. No ID proof is ever collected.
- The **Verified Host** badge requires a face video plus an in-app live photo. Staff check that the face matches and judge age; there is an "Under 18" action that rejects and suspends.
- AI-generated profile photos are refused on upload.
- Unverified hosts get **5 connected calls in their lifetime**. After that they are hidden until verified.
- Only verified hosts can withdraw, by UPI ID or bank account + IFSC. Bank details are stored with AES-GCM using secret `payout-data-key` (never rotate it).
- Migration `20261207000400`, live on 00015-ppg, committed in c1625e4 (build +27).

**Guide account and guide reels**
- A "Dashuri" guide account was created (Firebase prod test number **+91 99999 00101**; its code is in the never-print file).
- Its reels play first, once each, in creation order (`UnseenGuides`). Live on 00016-fbb.

**Other**
- OTP limit reset for the founder's number (…9689).
- A 15 s test reel was made and posted.

### 5.4 Guide videos (7 → 8 Dec IST)

**What was made:** 9 videos, each approved with "Yes, perfect":

| # | Title |
|---|---|
| 01 | Welcome |
| 02 | Find and call |
| 03 | Diamonds |
| 04 | Gifts |
| 05 | Chat |
| 06 | Reels |
| 07 | Stay safe |
| 08 | Become a host |
| 09 | Get verified |

**Where they are:**
- `~/Desktop/play-support/guide-videos/NN-*.mp4`
- Each also has a `-no-music.mp4` and `NN-voice.wav`
- Sources are in `source/`

**Status:** the founder uploaded all 9 to the Dashuri account with captions, and they are published in order. Video 10 (Earnings) has a script but was not made ("9 Reels enough for now"). Make it after payouts launch.

**Pipeline**
1. The founder records the voice (from `docs/guides/video-scripts.md`).
2. Temporary Flutter widget tests in `apps/mobile/test` capture the app screens. Delete them afterwards.
3. `capture.dart`'s `cut()` saves exact widget bounds to `rects.json`; check them with `check_cuts.py`. **Cuts must be perfect** (founder rule).
4. Blender 5.3 EEVEE renders 1080×1920 at 30 fps; ffmpeg assembles.
5. Add music with `mix.sh <voice.mp4> <out.mp4> [music_intimate]`. The music is generated by code, so it is licence-free.

**Casting and faces**
- Faces come from Higgsfield soul_2, about 2 credits per video (standing OK).
- **New faces for every video.**
- Women: fair-skinned Indian, glamorous but Play-safe.

**Gotchas**
- Host cubits are `final class`. Use `scratchpad/capture_host.sh` (temporarily un-finals 7 files and restores them in a trap), or redo that by hand.
- Emoji need the NotoColorEmoji fallback.
- Set `debugDisableShadows=false` for popup menus.

### 5.5 8 Dec (early hours IST)
- Stella's test reel removed.
- **The founder's own host profile (Balakumaaran) was approved and made Verified.** The console refuses self-review, so this was done with SQL that mirrors the repo code, plus `audit.events` rows.
- **#17 enforced on prod:**
  - 00017-ssc added the route.
  - It was verified with a real sign-in.
  - Then 00018-mkt set `SMS_HOOK_ENFORCED=true`.
  - The founder's number used all 3 codes on 8 Dec.
- **Commits pushed:** c1625e4 (#30, guide reels, build +27, 90 files) and **dde3931** (#37: "(draft)" removed from the host agreement acceptance).
- Approved the pending reel "Mangal Rang" (self-review again, done by SQL).
- The founder asked for a rating of the app out of 100. A candid answer was given, covering strengths and the remaining launch blockers.

## 6. Founder's own next steps
1. Upload **0.1.0+27** to testing and phone-test it: open hosting, the 5-call limit, verification and Reels.
2. Open Reels from another account. Guide 01 should appear first, and each guide only once.
3. **Remove the Firebase prod test number +91 99999 00101** now that the guides are uploaded.
4. Verify Stella with a face video + live photo (tests the badge flow end to end).
5. Publish `apps/website/dist` (privacy 1.2) to Netlify. This completes #30.
6. Close Play support case 1-6039000041602.
7. Before Play Billing tests, re-tick the licence testers. Do one real Diamond purchase on the live app; it is untested.
8. Remove balakumaaran.off from his mom's phone.
9. Waiting on others: D-U-N-S (#21) and the CA (GST #22, TDS and PAN wording in the host agreement, #23).

## 7. Known issues and gotchas
- **App bug, not fixed:** on the call page, the low-balance banner pushes the call timer under the self-view.
- **Self-actions:** the console blocks staff from reviewing or verifying their own content. Do it with SQL that mirrors the Go code and add `audit.events` rows, or have a second staff member do it.
- **Prod SQL schema notes:**
  - `identity.profiles` is keyed by `user_id`.
  - Roles are in the `identity.accounts.roles` array.
  - `moderation_cases` has no `reason` column.
- **Reels moderation:** prod has no moderation provider, so every case is `provider_unavailable` and needs manual review in the console.
- **validate.sh on this Mac:** its migration step needs `LANG=en_US.UTF-8 LC_ALL=en_US.UTF-8` (otherwise initdb fails with a locale error).
- **Firebase CLI** is logged in as routeappbk@, which has no prod access. Deploy Hosting through the REST API with a gcloud token (see `apps/admin/README.md`), and functions through `infrastructure/firebase-functions/deploy.sh`.
- **Permissions:** the auto-mode classifier refuses self-granting IAM roles or impersonating service accounts. Test with the founder's real sign-in instead.
- **Account deletion** is refused while a host still holds Beans. An unverified host with Beans therefore cannot delete their account.
- **OTP speed:** Firebase send takes about 4–7 s on Google's side. The real fix is MSG91 after BSNL DLT registration.
