# Claude Handover: 8 Dec → 12 Dec 2026 (all projects)

**For the next Claude.** Read this first. Then, if you need older history, read:
- `docs/CLAUDE_HANDOVER_2026-12-08.md` (3–8 Dec), `docs/HANDOVER_2026-11-30_ACCOUNT_SWITCH.md`, and `docs/HANDOVER.md`.
- The memory notes in `~/.claude/projects/-Users-balakumaaranbharathiyar-Development-projects-dashuri-mvp/memory/`. `MEMORY.md` is the index; `production-pending-42.md` is the numbered checklist.
- `docs/DASHURI_COMPLETE_OVERVIEW.md` for the whole system: stack, flows and money.

This file contains **no secrets**. Never put secrets, OTP codes, keys or card details into chat, files or memory.

---

## 0. Where things stand (12 Dec 2026, about 02:00 IST)

- **Google granted Play production access** for Dashuri (12 Dec).
- **Build 0.1.0+33 passed Closed-testing review.** It is the build to promote to Production. **Never +31** (it still has the in-app Razorpay tab).
- **The production final clean wipe is DONE** (12 Dec). Production now holds only:
  - the owner's staff login;
  - the official "Dashuri" account with its **9 promotion/guide reels**;
  - the packs, gifts, cities and moderation lists.
- **API live revision:** `dashuri-api-00040-nev` (tag `otpclean`). Rollback: `00038-don` (tag `playonly`).
- **Founder's next step:** promote **+33** to Production. Play Console: Test and release → Production → Create new release → Add from library → 0.1.0 (33), India only, staged rollout. Release notes were drafted in chat.
  - After that: one real Rs 19 purchase and one call on the clean system, then watch the logs and the reconciliation job.

---

## 1. The founder and standing rules (keep all of these)

**Who he is**
- Balakumaaran Bharathiyar, Palani, Tamil Nadu.
- Solo founder of **BK Enterprises** (sole proprietorship, GST, Udyam; SBI current account opened 1 Dec).
- Flutter developer.
- Full profile: `~/Downloads/Balakumaaran_Profile_for_Claude.md`. It contains sensitive notes; never quote it publicly.

**How to work with him**
- Address him as **"sir"**.
- Be direct and specific. Separate facts, assumptions and recommendations, and say "unknown" rather than guess.
- He often follows over Remote Control, so end with one clear question when a decision is his.
- **Cloud costs minimal.** He can't absorb bills; a bank account is linked to GCP. Use free tiers, and ask before anything paid.
- **No commit, push, deploy, hosted migration or outward-facing action without his word.** One approval covers one action.
- **Secrets never go through chat.** He types them into hidden-input scripts such as `scripts/prod-secret.sh` and `scripts/prod-r2-secrets.sh`.
- **Never print or send** `~/Desktop/play-support/dashuri-account.txt` (the Dashuri guide account's sign-in code).
- **Developer-owned QA.** Run all automated and emulator tests and write the QA report yourself. The founder only does the final two-phone acceptance.
- **Plans go in chat, not plan docs.**
- **Keep these out of commits:** `apps/mobile/ios/**/Package.resolved` and `apps/admin/firebase-debug.log`.
- **Never use the product-level "Delete" button** in Play Console; deactivate instead.
- **Things I must not do for him:**
  - type OTP or verification codes into sign-in screens; he types them, even in his own app;
  - approve dual-control actions by faking a second approver;
  - grant myself IAM roles.
- He refers to checklist items by number ("#15?", "?/41").
- Commit trailer: `Co-Authored-By: Claude <model> <noreply@anthropic.com>`.

---

## 2. Dashuri: product and money (current rules)

Dashuri is an India-first, 18+ app where customers pay for one-to-one video calls with hosts.
- **Stack:** Flutter app, Go modular monolith on Cloud Run, Supabase Postgres, Stream Video, Cloudflare R2 for reels, Firebase phone auth, Play Billing.
- **Repo:** `github.com/ifbkelse-art/dashuri_mvp` (private).

### Economy V2 (shipped 10 Dec)
- **Diamonds:** 63 Diamonds per ₹1 on direct/web, plus a 0–15% pack bonus. **Play packs give 85%** of the direct amount.
- **Hosts:** earn **0.6 Beans per Diamond**; **200 Beans = ₹1**. Beans are held for 7 days.
- **Call prices by level** (L1–L5 = XP levels; above 5 counts as L5): 600 / 900 / 1200 / 1800 / 2400 Diamonds per minute, billed per second. Hosts can no longer set their own price.
- **Gifts:** 10–30,000 Diamonds, in multiples of 5.
- **Play products (India only, Active):** the 8 packs `diamonds_1020` (Rs 19), 2680, 5570, 14400, 29395, 59915, 152560, 307855.
  - The old 6 (`diamonds_4000`, 12500, 26000, 54000, 140000, 290000) are **deactivated** (not deleted).
  - The Rs 1 test pack `diamonds_40_test` is inactive.
- **Withdrawals:** live, manual UPI or bank payout by finance from SBI, with a UTR recorded. **5% processing fee** (`PAYOUT_FEE_BPS=500`).
  - **No PAN and no TDS** (founder's decision, 10 Dec, risk explained; don't re-propose).
  - Only **Verified Hosts** can withdraw.

### Billing model for production (10 Dec, revised)
- **Google Play Billing only.** Razorpay is dormant for new purchases everywhere, the website included.
  - Switches: `RAZORPAY_WEB_CHECKOUT_ENABLED=false` and `RAZORPAY_ENABLED=true`, so old orders still refund and reconcile.
  - Doc: `docs/engineering/PLAY_BILLING_ONLY_MODE.md`.
- **Why:** the personal Play account isn't eligible for user choice billing. Reconsider after D-U-N-S and an organisation account.
- **Razorpay itself is LIVE and proven:** a real Rs 1 UPI payment on 9 Dec, with fixed egress IP 8.234.71.26 (Cloud NAT). The admin console can issue refunds.

### Refunds and chargebacks (#15, decided 10 Dec)
- **No automatic refunds.** Customers contact support with proof, and staff decide.
- Razorpay refunds: admin console → Finance → Payments → Refund. Play refunds: Play Console → Order management.
- **Hosts are never clawed back; Dashuri absorbs losses.** The clawback is not built.
- Doc: `docs/finance/CHARGEBACK_BEAN_RECOVERY_PROPOSAL.md` (status: DECIDED).

### Open hosting and verification (#30)
- **Hosting:** anyone 18+ can host without approval. No ID proof is ever collected.
- **Verified badge:** requires a face video plus an in-app live photo; staff judge the face match and age, and there is an "Under 18" action.
- **Unverified hosts:** 5 connected calls in their lifetime, then hidden until verified.
- **Bank details:** sealed with AES-GCM using secret `payout-data-key`. **Never rotate it.**

---

## 3. Dashuri: production infrastructure (12 Dec)

### Where it runs
- **GCP project:** `dashuri-prod`, asia-south1.
  - API: `https://dashuri-api-72063431127.asia-south1.run.app`.
  - The website proxies `/api` through `https://dashuri.in/api/...`.
- **Supabase prod:** `qrexseposyzqzjpyxslv` (Free plan).
  - Dev Supabase: `aesecwotyjtmmrexogiy` (project "dashuri").
  - Other Supabase projects (Medibase, routeappbk, youarenotalone-staging) are inactive or unrelated.
- **Cloud Run revisions** (newest first). Tags are kept for rollback, and only one gets traffic.

| Revision | Tag | What |
|---|---|---|
| **00040-nev** | otpclean | **live 100%**: `OTP_UNLIMITED_NUMBERS` removed (12 Dec) |
| 00038-don | playonly | Play-Billing-only mode (Stage G) |
| 00036-laf | audit | audit fixes |
| 00034-wex | econv2 | Economy V2 |
| 00032-faq | moneyfix | money-audit fixes |
| 00030-yic | payouts | payouts on, 5% fee |
| 00028-fam | rzplive | Razorpay live |
| 00026-von | vpctest | VPC egress test |
| 00021-lw9 | — | saved hosts, exit confirm, double-tap |
| 00020-mkf | — | Dashuri Admin staff accounts |

- **Prod flags:**
  - `PAYOUTS_ENABLED=true`, `PAYOUT_PROVIDER=manual`, `RAZORPAY_ENABLED=true`, `RAZORPAY_WEB_CHECKOUT_ENABLED=false`, `PLAY_ALT_BILLING_ENABLED=false`;
  - `REELS_ENABLED=true`, `SMS_HOOK_ENFORCED=true`;
  - `REELS_GUIDE_CREATOR_ID=2be8b31a-5ae5-426b-af0d-b86768d86587` (the official Dashuri account);
  - Play package `com.bkenterprises.dashuri`.
  - Prod config isn't in code: audit finding P1-7, and `api.service.yaml` is stale.
- **Jobs:** Cloud Scheduler calls `/internal/jobs/tick` every minute. About 28 jobs run inside the API, claimed via `platform.job_runs`.
- **Monitoring:**
  - Cloud Monitoring emails go to ifbkelse@gmail.com: API down, production errors, and a "jobs tick stopped" absence alert.
  - Healthchecks.io pings run independently of Cloud Monitoring (commit e47ac6e).

### Backups
- Cloud Run job `dashuri-db-backup`, nightly at 03:00 IST, writes to `gs://dashuri-prod-db-backups` with a 30-day lifecycle.
- Restore with `scripts/db-restore.sh`, into a fresh migrated project only.
- **Storage files are not backed up.** The Free plan has **no point-in-time recovery** (audit P0-2).
- The pre-wipe backup is `db/2026/12/11/2026-12-11T194833Z/`: 3 files, 78 tables, verified intact.

### Media and outside services
- **Cloudflare R2:** bucket `dashuri-reels-prod`; account id is in the API env. Videos are processed by Cloud Run job `reels-process-media` (ffmpeg).
- **Supabase Storage:** buckets `profile-photos` and `host-verification-evidence`.
- **Firebase Auth** (phone OTP) on project dashuri-prod. A blocking function `beforesmssent` caps SMS codes at 3 per number per IST day.
  - The **Firebase CLI on this Mac has no prod access** (it's logged in as routeappbk@). Use the REST API with a gcloud token: Identity Toolkit for users, Hosting REST for the admin console. The scratchpad script `hosting_deploy.py` handles Hosting, with recipe notes in `apps/admin/README.md`.
- **Stream:** API key `n6mz9v9jkks7`; the secret is in Secret Manager (`stream-api-secret`).
  - Two Stream *dashboard* users (`balakumaaran`, `onboarding-system`) can't be deleted through the API, and that's fine.
- **Secrets** (Secret Manager, dashuri-prod): `database-url`, `backup-database-url`, `payout-data-key`, `play-service-account`, `r2-access-key-id`, `r2-secret-access-key`, `razorpay-key-secret`, `razorpay-webhook-secret`, `stream-api-secret`, `supabase-secret-key`, `healthchecks-ping-key`.
  - The runtime SA `dashuri-api-runtime` needs a manual `secretAccessor` grant for each new secret. `prod-secret.sh` grants the wrong SA.

### Admin console and website
- **Admin console:** https://dashuri-admin.web.app, an installable PWA.
  - Sign-in is **staff only**: email + password + authenticator (TOTP). Staff accounts are strictly separate from app accounts.
  - **Dual control:** ledger adjustments need a second staff member. Nobody can adjust their own account, and the proposer can't approve. The database enforces `approved_by <> proposed_by`.
- **Website:** https://dashuri.in on Netlify (free plan, manual drag-and-drop upload, not Git-linked). Policy 1.3; the web app is at `/app/`.
  - The Razorpay review of dashuri.in was submitted with reviewer login +91 99999 00101.

---

## 4. Dashuri: work log, 8 → 12 Dec

### 8 Dec
- **Dashuri Admin app** (2062551), live on 00020-mkf.
  - Staff accounts: owner `ifbkelse@gmail.com`; Sri Sakthi was planned as admin (`srisakthijo@`) but was never created.
  - Reels in the console now refetch review links older than 12 minutes.
- **Fixes:** the call self-view is clear of the bars (47c9d19), and guide reels stay in "For you" after being watched (8d1b09c).

### 9 Dec
- **Full simulator QA** of customer and host flows. Report: `docs/release/QA_REPORT_2026-12-09.md`. Fixes in 3f87a58.
- **Saved hosts** with online push alerts, an "Exit Dashuri?" confirm, and double-tap to like a reel (6b0a345, app +28). Live on 00021-lw9, migration `20261209000100_favourite_hosts`.
- **Razorpay in the app** with prefill (2c567b4, 2ddee41). The Rs 1 test pack shipped in +29.
  - **First real live payment:** Rs 1 by UPI on 00028-fam, credited exactly once.
  - Razorpay's "mobile number" screen appears only for invalid-looking test numbers; real numbers skip it.
- **#16 Play Integrity proven:** a Play-installed build signed in with no reCAPTCHA page.
- **Founder's Rs 500 test withdrawal was PAID** (Rs 475 + Rs 25 fee, UTR recorded) → #46 done.

### 10 Dec
- **Payouts live** with a 5% fee and no TDS/PAN (a3f879a, app +30), on 00030-yic. The admin console shows gross, fee and net.
- **Money audit fixes** (f342ca4), on 00032-faq:
  - no double refund after a lost response;
  - the fee is booked to `sys_bean_payout_fee`;
  - a UTR reuse guard;
  - a fix for Bean-release starvation.
- **Economy V2** (de98973, c759c1a, app +31), on 00034-wex:
  - migration `20261210000300_economy_v2` and rule set `2026-12-10-economy-v2`;
  - the 8 new Play products were created, and the old 6 deactivated at the founder's request.
- **Web:** the buy page shows the direct amount (4ec1da5). Razorpay website checkout replaced PayU (ee0f857). dashuri.in readiness work (58ed06a).
  - **dashuri.in went LIVE**; the founder uploaded it to Netlify.
- **Decisions:** #15 no-refund policy (§2), so **29/41 done**.
- **Docs written:**
  - `docs/DASHURI_COMPLETE_OVERVIEW.md`;
  - a two-phone tickable checklist PDF, `docs/release/Dashuri_two_phone_checklist_+31.pdf`;
  - a D-U-N-S follow-up email draft.
- **Architecture audit** (separate session, 25 areas): `docs/audit/ARCHITECTURE_AUDIT_2026-12.md`.
  - **P0-1:** Razorpay offered in the Android app outside Play's choice screen.
  - **P0-2:** prod DB on the Supabase Free plan (no point-in-time recovery, files not backed up).
  - **P1s:** test purchases credited real Diamonds; reconciliation findings never alerted; deactivated packs couldn't credit late purchases; payout review shows no fraud signals; no tick-stopped alert; CI skipped money tests; prod config not in code.
  - Fixes in 33b4953 and 8271aa2:
    - the Play build hides direct Razorpay;
    - licence-tester purchases are rejected in production unless `PLAY_CREDIT_TEST_PURCHASES` is set;
    - retired packs are still credited when verified;
    - reconciliation findings now log at ERROR;
    - the tick logs a heartbeat;
    - CI runs the integration, admin and SMS-hook tests.
- **Stage G Play-Billing-only mode** (5baa4f9), on 00038-don. Builds +32 (3a0a9b3) and **+33** (65c65da, with dashuri.in legal links).
- **Play production access applied for** at 21:18 IST. +33 went to Closed-testing review with the 18+ content rating, data safety and privacy URL.
- **Google Play purchase issue (10 Dec):** Play said "item could not be found" for the new products, right after they were created. Likely propagation delay; not re-tested since.

### 11 Dec
- Release notes written for 0.1.0 (31).
- The founder proposed +1,00,000 Beans each for himself and Sri Sakthi in the console.
  - **They were never approved** (needs a second staff member) and **were wiped on 12 Dec**.
- The founder added an admin **"Gandhi Mahaan"** (email balakumaaran.off@gmail.com, the founder's own second address). I warned that self-approval through it would make dual control meaningless.
  - **Removed by the wipe** (owner only kept).
- **Android emulator:** I created a **Pixel_8a_API_35** emulator (Play Store image) and switched on the Mac keyboard (`hw.keyboard=yes`). The window was later closed.

### 12 Dec
- **Production access GRANTED. +33 passed review.**
- **Final clean wipe** (plan approved "Yes, owner only"; "except the 9 Dashuri promotion reels"; then "Yes, run it"):
  1. **Fresh backup** (see §3).
  2. **DB wipe** in one transaction with built-in checks, using `scripts/ops/final_clean_wipe.sql` (uncommitted; rehearsed on dev with rollback first).
     - Reel review history is append-only, so it was truncated for all reels.
     - Wallets are recreated automatically on first use.
     - After: 1 staff member, 2 identity rows (owner staff identity + Dashuri account), 9 reels, 0 postings, all 4 append-only triggers in place.
  3. **Firebase:** all 15 sign-in users deleted.
  4. **Supabase Storage:** 10 files deleted; the Dashuri profile photo kept.
  5. **R2:** 40 files of the 2 removed reels deleted; 213 files of the 9 reels kept.
  6. **Stream:** 6 app users hard-deleted.
- **OTP_UNLIMITED_NUMBERS removed** from prod: new revision 00040-nev, health check 200.

---

## 5. Dashuri: open items

### Founder actions
1. Promote **+33** to Production (India only, staged rollout), then make the Rs 19 purchase and one call.
2. **Declare trader status** in Play Console (the blue banner). Advice already given: trader, with `contact@bkenterprises.space`, a business phone and the Udyam address.
3. In the Firebase console → Phone numbers for testing: **remove +91 99999 00099** now. **Keep …00101** until Razorpay finishes reviewing dashuri.in; then remove it too, along with the reviewer accounts.
4. Sign in to the admin console again; the wipe removed his sessions.
5. **Add a real second staff member** (Sri Sakthi) for dual control. Owner → Admins → Add an admin → send the setup link privately, never as a screenshot.
6. **D-U-N-S follow-up** with D&B. RM Yuvashree Rajasekaran was to make contact; decline paid upsells.
7. Close Play support case 1-6039000041602 (install error 1010; cause was stale Play Store data).
8. The Razorpay **dev webhook** (pointing at dashuri-dev) is still enabled on the LIVE Razorpay account. Ask him whether to disable it.

### Engineering follow-ups (each needs his go)
- **Audit P0-2:** consider Supabase Pro for point-in-time recovery, and back up Storage files. This is a paid decision.
- **Audit P1-4:** fraud and collusion signals in payout review.
- **Audit P1-7:** put the prod config into the repo.
- After the first real users: check the reconciliation runs. The 11 Dec 03:30 run reported a "payouts discrepancy", which the wipe has since made moot; confirm the next runs are clean.
- **Known app bug:** the low-balance banner on the call page pushes the timer under the self-view.
- **Known limitation:** staff ids differ from app user ids, so the "own withdrawal/refund" checks never trigger. The suggested fix is to link each staff member to their app account.

### Checklist (#1–#42; #29 obsolete): 29/41 done
**Open:**
- **#21** user choice billing (blocked on D-U-N-S)
- **#22** GST rate from the CA
- **#30** website and badge end-to-end
- **#31** physical-device QA
- **#32** clean-checkout release build
- **#35/#36** web app and website items
- **#38** lawyer review
- **#39** testers: done in practice, since production access was granted
- **#40** Play declarations: trader status left
- **#41** screenshots and reviewer accounts
- **#42** release

### Uncommitted in the dashuri_mvp tree (commit only on his word)
- `scripts/ops/final_clean_wipe.sql`
- `docs/CLAUDE_HANDOVER_2026-12-12.md` (this file)
- `founder/`
- `.claude/skills/` (founder-* business skills)
- `docs/release/PRODUCTION_DEPLOY_CHECKLIST_2026-12-10.md` (modified)
- Excluded as always: `Package.resolved` ×2 and `apps/admin/firebase-debug.log`.

### Gotchas learned this period
- **The ledger and audit tables are append-only.** This covers `journal_entries`, `postings`, `xp_events`, `audit.events`, `finance.webhook_events` and `reels.moderation_decisions`, which carry triggers. `TRUNCATE` bypasses the row triggers; `DELETE` is refused.
- **`staff.members.id` references `identity.accounts`.** Never delete the owner's staff identity row.
- **Balance rows are lazy:** `ledger.balances` rows are created on the first posting.
- **Cloud Run traffic is pinned to a revision.** Deploy with `--no-traffic --tag <name>`, health-check the tag URL, then run `update-traffic --to-revisions <rev>=100`.
- **Supabase MCP `execute_sql`** returns only the last statement's result.
- **Emulator:** a new AVD has `hw.keyboard=no`. Set it to yes in `~/.android/avd/<name>.avd/config.ini` and restart.
- **validate.sh** needs `LANG=en_US.UTF-8 LC_ALL=en_US.UTF-8` on this Mac.

---

## 6. Other projects (activity since 8 Dec, and their standing state)

### BK Enterprises website: `~/Development/projects/bkenterprises`
- Private repo `ifbkelse-art/bkenterprises`, branch `website-build`, PR #1. Status file: `docs/PROGRESS.md`.
- **Live since 7 Dec** at **bkenterprises.space** (domain at Hostinger) on Cloudflare Workers (static export + `worker/index.ts`).
  - Email: `contact@bkenterprises.space` (Hostinger mail). The contact form delivers.
  - Email Routing is enabled only on `notify.bkenterprises.space`. **Never on the apex**, because it would replace the Hostinger MX.
  - Last deploy: 21d0044 (auto-reload after a deploy, plus a styled error page).
- **Open:**
  - Founding date conflict: the founder says 20 Jan 2023; Udyam says incorporated 17 Jan 2024, commenced 20 Jan 2024.
  - Never use `contact@bkenterprises.host`.
  - Verified social links and counsel review of the legal copy.
  - **No fabricated company info**: ask the founder.
- Earlier the founder said he may register a **new Pvt Ltd company**; status unknown.
- **10 Dec:** trader-status advice for Play (see §5).

### IndiaGeo API: `~/Development/earnings-api-india-api`
- Live at **indiageo.online**: Cloudflare DNS, a site Worker, and api.indiageo.online. **Development is closed (4 Dec); maintenance only.**
  - No new features. The launchd job `com.indiageo.daily-load` stays disabled.
- Its own rules: same as Dashuri (ask before deploy, push or spend; secrets typed by the owner).
  - It shares nothing with Dashuri or Route, and the owner avoids Razorpay for IndiaGeo.
  - Full state is in `HANDOVER_TO_NEW_CLAUDE.md` at the repo root (untracked on purpose; never commit it).
- **Paytm gateway review (8–10 Dec):**
  - Added `/checkout`, `/shipping-policy`, new Terms/refund/About text, and a one-plan-at-a-time rule (pricing shows "In use").
  - Test payments work with staging credentials.
  - Committed **72813c3 locally, not pushed**.
  - Paytm said the earlier "activated" status was a glitch and asked about data sourcing and personal data; the About page now says no personal data.
  - **Awaiting Paytm's pending-items list.**
- **9 Dec:** downloaded data.gov.in datasets (villages, pin codes, local bodies; 720,758 village rows) after a Janparichay login.
- `wrangler login` had expired. Deploys went through the Cloudflare MCP or the settings API.

### Figma auth screens: `~/Development/help-gumroad-auth` (7 Dec)
- Five auth-screen sets (UI/UX only) for different app ideas: social, healthcare, fintech, food delivery, travel.
- File: "Auth Screens — UI/UX (Part 2)", `figma.com/design/NYNOLA0xNMbxi7r2bKiT6Q`.
- The Food delivery and Travel sets weren't visually checked, because the Figma Starter plan blocked MCP calls. Re-check when the limit resets.

### Veil invite-only chat: `~/Projects/chat_app`
- Flutter + Supabase, local only (Phase 1–2 done 17 Nov). Nothing is committed: 191 files are staged. There is no hosted project or signing yet.
- Local Supabase runs on ports 55321–55329. **Never stop** the youarenotalone stack on 543xx.
- Resume from `PROJECT_STATUS.md`. No activity since then.

### youarenotalone: `~/Development/prod/youarenotalone`
- A staging setup on Supabase, Cloudflare, Razorpay and OpenAI was worked on 14 Nov. The Supabase project `youarenotalone-staging` is **paused**.
- **Security note:** on 14 Nov an OpenAI API key was pasted into that chat in plain text. **Advise the founder to revoke and rotate it** at platform.openai.com. Never copy it anywhere.

### Older Dashuri folders, all superseded by `dashuri_mvp`
- `~/Projects/Dashuri`: simulation, the architecture scaffold, and the 94-screen design handoff from 19 Nov.
- `~/Development/prod/dashuri-main`: the founder's hand-written `core/foundation` (Result, errors, validators) learning project, plus a study-guide PDF from late October.
- `~/Development/prod/dashuri`: an October experiment; the Supabase integration there was undone.

### Others with no activity since 8 Dec
- Route: on Play.
- mumoca, RailConnect, Kolam / KOLAM-AI-Creative-Studio, Ramayana, YANA, himd, ACE-Step.

---

## 7. Quick commands

**Check production health and the live revision**

```bash
curl -s -o /dev/null -w "%{http_code}\n" https://dashuri-api-72063431127.asia-south1.run.app/readyz
```

```bash
gcloud run services describe dashuri-api --project dashuri-prod --region asia-south1 --format="value(status.traffic)"
```

**Run a backup now** (it's the existing job, so there's no new cost)

```bash
gcloud run jobs execute dashuri-db-backup --project dashuri-prod --region asia-south1 --wait
```

**Safe deploy pattern** (only with the founder's go)

```bash
gcloud run services update dashuri-api --project dashuri-prod --region asia-south1 --update-env-vars KEY=VALUE --no-traffic --tag <tag>
```

```bash
gcloud run services update-traffic dashuri-api --project dashuri-prod --region asia-south1 --to-revisions <revision>=100
```
