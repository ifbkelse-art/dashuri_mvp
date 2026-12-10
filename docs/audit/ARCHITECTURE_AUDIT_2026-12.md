# Dashuri architecture audit (December 2026)

**Written 10 December 2026.** This audit was read-only and checked against the repository. It made no code changes, no production changes, no commits and no deploys.

- **Repository state:** `main` at `4ec1da5`. Uncommitted at the time were docs and the two iOS `Package.resolved` files; no Go or Dart source files were uncommitted.
- **Method:** I read the code, migrations, scripts and release docs. I ran the full local validation (below). Every finding cites a file and line, or is labelled **unverified risk**. Production was not queried. Where production state is stated, it comes from repo docs or project notes and is marked as such.
- **Fixed inputs:** the Economy V2 commercial rules (63 Diamonds per ₹1, the 85% Play amount, 0.6 Beans per Diamond, 200 Beans = ₹1, level prices, the 7-day hold, the 5% fee, no TDS/PAN, no automatic refunds, no host clawback) are treated as fixed. No finding asks to change them.

### Local verification run (10 Dec 2026)

| Check | Result |
|---|---|
| `scripts/validate.sh`: Dart format, `dart analyze --fatal-infos`, dependency rules | pass |
| Flutter/Dart tests (20 packages) | **1,621 passed** |
| Go `gofmt`, `go vet`, `go test -race` (42 packages), build of `api` + `worker` | pass |
| `scripts/validate-migrations.sh` (40 migrations on Postgres 17) | **39/39 invariants pass**¹ |
| `scripts/test-backend-integration.sh` (real Postgres, `api_service` role) | **43 packages ok, 0 FAIL** |
| Admin console `vitest run` | **63 passed** (9 files) |

¹ The first run failed with `initdb: invalid locale settings` because my shell had no `LANG` set. CI sets `LANG=en_US.UTF-8` (`.github/workflows/validate.yml:29-30`), and the rerun with the locale passed. This is an environment issue, not a code defect.

### Status labels used

**Verified** = implemented and verified (code + a passing test, or a documented production proof). **Unverified** = implemented but unverified. **Partial**. **Documented only**. **Missing**. **Broken**. **Deprecated**.

---

## 1. Executive summary

Dashuri's core is unusually well built for a one-person, three-week codebase:
- a **double-entry ledger** that the database itself enforces (append-only triggers, balanced-entry constraint trigger, non-negative CHECK);
- **idempotency checks on every money movement** (an idempotency key reused with a different payload is refused, not treated as a replay);
- **row-lock ordering** that rules out deadlocks;
- **"never trust the payload"** webhook handling with re-fetch from the provider;
- real-Postgres integration tests of the money edge cases.

I found **no defect in the ledger, call settlement, gift or payout arithmetic**.

The material risks sit **around** that core, not in it:

1. **Platform/policy risk:** the Play-distributed Android app sells Diamonds through Razorpay outside Google Play's choice screen. The repo's own code comments say this channel must not be used in production.
2. **Infrastructure risk:** production money data runs on the **Supabase Free plan**. That means no point-in-time recovery (up to 24 h of payments, calls and payouts could be lost), hard quotas, and service restriction instead of overage. The repo's own cost doc calls this unacceptable for a paid product.
3. **Silent-failure risk:** payment and payout reconciliation findings, and a stopped job scheduler, **never reach the founder's inbox**.
4. **Money-leak paths at the edges:**
   - Play **test purchases** credit real Diamonds;
   - Play purchases of **deactivated products** can never be credited;
   - with the "never claw back hosts" decision, payout review has **no fraud signals**.
5. **Process risk:** CI does not run the money integration tests, and production configuration exists only on the live Cloud Run revision, not in code.

None of the fixes needs new infrastructure: no Redis, Kafka, Kubernetes or microservices. Almost all are small code or config changes. **Two need a paid decision from the founder:** Supabase Pro, and possibly Google's user choice billing enrolment, which is already blocked on the D-U-N-S number.

---

## 2. Ranked P0 / P1 list

| Rank | ID | Finding | Area | Status | Fix size |
|---|---|---|---|---|---|
| 1 | **P0-1** | Android app offers direct Razorpay checkout (`channel: web`) outside Google Play's choice screen; the repo says this must never run in staging/production | 7, 6 | Implemented; policy compliance **unverified risk** | S (config) / M (code) |
| 2 | **P0-2** | Production database on Supabase **Free** plan: no PITR (RPO ≈ 24 h for a money ledger), hard quotas with restriction, Storage files not backed up | 21, 23, 4 | Partial | S (paid plan) + S (storage backup) |
| 3 | **P1-1** | Google Play **test (licence-tester) purchases** credit real Diamonds → real Beans → real rupee payouts | 7, 5 | Broken (guard missing) | S |
| 4 | **P1-2** | Payment and payout **reconciliation findings never alert** (logged at INFO); "customer charged, no Diamonds" can sit unseen | 22, 6, 9 | Partial | S |
| 5 | **P1-3** | Play purchases of **deactivated products** (the 6 pre-V2 packs) can never be credited: pending or late purchases fail with `product_unknown` | 7 | Broken (edge) | S |
| 6 | **P1-4** | Payout review shows **no fraud/collusion signals**. Under the no-clawback decision, a self-refund (Play 48 h refund, chargeback) spent on a colluding host turns into cash | 9, 15 | Missing | M |
| 7 | **P1-5** | **No alert if the job tick stops** (paused or deleted scheduler, IAM change): Bean releases, reconciliations, purges and polls stop silently | 11, 22 | Missing | S |
| 8 | **P1-6** | **CI skips the money integration tests** (43 packages), admin tests and the Firebase hook tests | 20, 19 | Partial | S |
| 9 | **P1-7** | **Production configuration is not in code.** `api.service.yaml` is stale versus prod; env vars, secrets bindings, NAT/IP and scheduler exist only in the live project | 21, 23 | Partial | M |

P2/P3 items are in the per-area sections and in the remediation order (§5).

---

## 3. Per-area findings

### Area 1: Overall system architecture
**Implementation**
- A Flutter Android app, a React web app and a React admin console all call one Go **modular monolith** on Cloud Run.
- Supabase provides Postgres, Realtime and Storage; Firebase provides phone OTP, FCM and Hosting; Stream provides video; Razorpay and Google Play take payments; Cloudflare R2 plus a Cloud Run ffmpeg job handle Reels.
- Composition is in `backend/internal/app/app.go` and the `wire_*.go` files. Modules own handlers, services and ports (`backend/internal/modules/*`); adapters implement the ports (`backend/internal/adapters/*`).

**Assessment:** sound, and right-sized. There is one process, one database and Postgres-backed coordination (job claims `platform.job_runs`, idempotency, reservations). That is the right shape for this scale and budget, and nothing in the repo measures a load that would justify Redis, queues or splitting services.

**Weaknesses**
- External dependencies are many (Supabase, Firebase, Stream, Razorpay, Play, R2, Netlify). Each one is a vendor-quota or outage risk, and most sit on free tiers (see Area 21).
- Several superseded rails are still wired in (Area 25).

**Status:** Verified. **Severity:** none beyond the areas below.

### Area 2: Flutter app (`apps/mobile`, `packages/*`)
**Implementation**
- Melos monorepo: 8 core packages and 13 feature packages (plus an empty retired `free_call` directory).
- Clean-architecture layers in each feature; BLoC/Cubit, `get_it`, `go_router`, `dio`.
- Feature isolation is enforced by `tool/check_dependencies.dart` (run in `validate.sh`).
- Sizes (lib / test lines): host 11,845/5,167; video_call 8,088/3,891; reels 4,644/2,288; purchases 4,307/1,912.
- 1,621 tests pass. One shared Realtime channel per topic (`packages/supabase/lib/src/supabase_realtime_gateway.dart:24-95`, private channels).

**Assessment:** good discipline. The tests are broad, and the dependency rules run on every validate.

**Weaknesses**
- **P2: no minimum-version / forced-update mechanism.** No route or config in the code or OpenAPI carries a minimum app version (searched `min_version`, `force_update`). If a money bug ships in an app build, the server cannot make old builds upgrade. *Missing.*
- **P2: client feature flags are compile-time.** They come from `--dart-define-from-file` (`apps/mobile/config/production.example.json`), so turning a client feature off needs a new Play release. Server flags do cover the money rails (Area 12). *Partial.*
- **P3: `apps/mobile/config/production.json` is git-ignored** (`.gitignore:22`) and exists only on the founder's laptop. A clean-checkout release build (#32) needs it recreated from `production.example.json`. The values are public, but losing the laptop costs time. *Documented only* (`docs/release/PRODUCTION_ENVIRONMENT.md`).
- **P3: `feature_host` is 11.8k lines.** A split (dashboard / earnings+withdraw / verification) would help maintainability.

**Improvements**
- Add `GET /v1/app/config` returning `min_supported_build` and kill switches; show a blocking "update" screen below it. **M**; no dependencies.

### Area 3: Go backend
**Implementation**
- 23 modules, 15 adapters and 10 platform packages; all wiring lives in `internal/app` and `internal/wiring`.
- Configuration is validated strictly, and production refuses unsafe settings:
  - test keys in production, and live keys outside it (`internal/platform/config/config.go:337-351`);
  - the dev JWT secret (`config.go:410-411`);
  - auto-approving unscanned photos (`config.go:396-397`).
- Errors are problem+json (`platform/apperr`); logging is `slog`.

**Assessment:** high quality. Ports and adapters keep providers swappable; Cashfree → Razorpay and Mux → R2 both proved it.

**Weaknesses**
- **P2: the job claim has no lease/in-flight flag.** `JobRunsRepo.Claim` (`internal/adapters/postgres/job_runs_repo.go:17-28`) only compares `last_started_at`, so a run longer than its interval can overlap the next run. Today every job is idempotent: ledger keys, row locks, `SKIP LOCKED` in Reels. So this is a latent risk, not a bug. *Unverified risk* for future jobs.
- **P2: the in-memory rate limiter grows without bound.** `TokenBucket.buckets` is never evicted (`internal/platform/ratelimit/ratelimit.go:48`). It also works per instance; the file header itself says so and points to ADR-007. On 256 MiB instances with min 0 the memory is reclaimed on scale-down, so the risk is low.
- **P3:** background sweeps are started with `go func()` from the request path (`internal/jobs/tick.go:89`). Under request-based CPU, Cloud Run throttles CPU after the response. Calls do not depend on it, because presence check-ins evaluate the call inline (`calls/presence.go:170`).

**Improvements**
- Add `running_until` to `platform.job_runs` and claim only when `last_finished_at >= last_started_at OR running_until < now()`. **S.**
- Evict buckets idle for more than 10 minutes. **S.**

### Area 4: Database (`supabase/migrations`, 40 files)
**Implementation**
- 18 domain schemas; nothing Dashuri-specific in `public`.
- **Deny by default:**
  - RLS is forced on every domain table, with policies only for `api_service`/`worker_service` (`20261117000600_access_control.sql:4-16`);
  - `anon`/`authenticated` get nothing (`:37+`);
  - later schemas (finance, reels, gifts, staff) enable RLS per table.
- Append-only triggers protect the ledger, rule sets and media events.
- 39 SQL invariants pass. Production migration history was realigned on 3 Dec (`docs/release/BACKUPS_AND_ALERTS.md`).

**Assessment:** excellent security posture for a Supabase project.

**Weaknesses**
- **P0 (shared with P0-2): Free plan.** See Area 21.
- **P2: the nightly ledger reconciliation scans the full table** (`sum(amount) group by account_id` over all of `ledger.postings`, `internal/adapters/postgres/admin_repo.go:53-60`). It is linear in history. That is fine for months, but it will compete with the 500 MB Free-plan cap and CPU later. *Unverified risk* (no volume measured).
- **P3: production migrations are applied by hand** through a Claude session or script; there is no migration-runner step in a pipeline. The history drift found on 3 Dec shows the risk is real (`BACKUPS_AND_ALERTS.md`, "Three migrations were applied with tool-generated version numbers").

**Improvements**
- Incremental reconciliation (check balances against postings since the last run, plus a full check weekly). **M.**
- One `scripts/prod-migrate.sh` that refuses to run unless the remote history equals the repo prefix. **S.**

### Area 5: Financial ledger (`ledger`, `economy`, `wallet`)
**Implementation**
- `ledger.Entry.Validate` (`internal/modules/ledger/ledger.go:122-145`) requires:
  - an idempotency key;
  - at least 2 postings;
  - no zero amounts;
  - postings balanced per currency;
  - each account in its own currency.
- `PostEntry` (`internal/adapters/postgres/ledger.go:26-83`) is the **only** writer of postings (verified by grep). It:
  - inserts the entry `on conflict do nothing`;
  - checks that a replay has **the same type and the same multiset of legs**, else `ErrIdempotencyConflict` (`:94-135`);
  - locks balance rows in ascending id order (`:171-189`);
  - lets the DB CHECK abort an overspend.
- In the DB:
  - the balance projection is updated only by trigger;
  - a deferred constraint trigger asserts every entry is balanced (`20261117000300_economy_and_ledger.sql:77-120`);
  - journal entries and postings are append-only (`:70-72`).
- Rules: `internal/modules/economy/rules.go:66-88` (V2). Beans are computed once per call or gift, rounding down (`:98-106`).

**Assessment:** **implemented and verified.** This is the strongest part of the system. The integration suites (`money_*_integration_test.go`, `economy_v2_integration_test.go`) pass.

**Weaknesses**
- **P2: the XP thresholds that decide host level, and therefore the call price, are marked `UNRESOLVED (P12)`** in code (`rules.go:42,78`). The level *prices* are fixed founder rules; the *thresholds* that move a host between them are still a proposal in code. Recording them as a founder decision is enough; no change of rule is implied.
- **P3: the sub-Bean residue policy is marked UNRESOLVED** (`rules.go:96-97`). With every price a multiple of 5 (`PriceStep`), gifts never leave a residue. Per-second call charges can (e.g. 600 × 7 s / 60 = 70 D → 42 B exact; odd second counts at other rates may drop under 1 Bean). This is immaterial, but should be recorded.
- **P3: the Bean clawback template still exists** (`ledger/templates.go:132-135`), with no caller. That is consistent with the no-clawback decision. Mark it deprecated.

### Area 6: Razorpay (`purchases`, `adapters/razorpay`)
**Implementation** (`internal/modules/purchases/gateway.go`)
- Order creation records our order **before** calling Razorpay, and refuses a mismatched provider order (`:120-152`).
- Verify needs a valid checkout signature, then still re-fetches the payments; only an **exact-amount captured** payment credits (`:186-212`, `:242-313`).
- Auto-capture fallback (`:270-286`). A second capture on the same order is audited for refund, not credited (`:303-311`).
- Webhooks:
  - signature checked over the raw body;
  - dedup by event id;
  - re-fetch, never trust the payload;
  - 503 on error so Razorpay retries (`:571-608`).
- Refunds: partial refunds go to review; a full refund reverses unspent Diamonds; a lost dispute reverses (`:361-400`, `:674-719`).
- Polling every 10 min; an order is never expired without a successful re-check (`:722-745`).
- Daily 3-day reconciliation repairs missed credits and records findings (`reconcile.go:57+`).
- Live proof on prod (₹1 UPI, 9 Dec), per project notes.

**Assessment:** **implemented and verified** (integration tests `money_razorpay_integration_test.go` and `money_fake_razorpay_integration_test.go`, plus the live proof).

**Weaknesses**
- **P1-2: findings are not alerted.** The job logs `slog.Info("payments reconciliation", … "discrepancies", n)` (`internal/jobs/money.go:158`). Only ERROR logs trigger the email policy (`scripts/prod-alerts-setup.sh:114-120`). So a `captured_not_credited` finding (`reconcile.go:35`) waits until someone opens the console.
- **P2: "paid after final" is audit-only.** A payment captured after we expired or failed the order is written to the audit log as `gateway.paid_after_final` (`gateway.go:335-338`), with no alert and no refund. The daily reconciliation catches it within 3 days, but see P1-2.
- **P2: a ₹1 test pack `diamonds_40_test` is still active in the repo's catalogue.** The V2 migration only moves it to sort order 9 (`20261210000300_economy_v2.sql:63`). Project notes say "hide before wider release".
- **P0-1:** see Area 7.

**Improvements**
- Log `discrepancies > 0` at ERROR (one line), or add a log-based alert on `discrepancies>0`. **S**; free.
- Make `paid_after_final` an ERROR log. **S.**

### Area 7: Google Play Billing (`purchases`, `adapters/googleplay`, `packages/features/purchases`)
**Implementation** (`internal/modules/purchases/service.go:191-293`)
- Token hash dedup, and a token is refused if it belongs to another account.
- The **obfuscated account id must equal sha256(user id)** (`:240-244`).
- Credit exactly once, then a server-side consume; failed consumes are retried on re-report (`:296-312`).
- RTDN through a Pub/Sub push with OIDC; the voided-purchase poll runs daily.
- Reversal takes back only unspent, unreserved Diamonds (`ReversalAmount`, `:445`).

**Assessment:** core flow verified (`money_play_integration_test.go`; worked on prod 1 Dec with the old products). Purchases of the new V2 products are **unverified** ("item could not be found", the known propagation issue).

**Weaknesses**
- **P0-1: direct Razorpay inside the Play-distributed app.**
  - The app's Razorpay tab sends `externalTransactionToken: directCheckoutToken` (`packages/features/purchases/lib/src/application/purchase_bloc.dart:356-361`), which becomes `{'channel': 'web'}` (`.../datasources/purchases_remote_data_source.dart:57-60`).
  - The server accepts that only when `RAZORPAY_WEB_CHECKOUT_ENABLED` is set (`gateway.go:94-97`).
  - The repo's own comments say the in-app route must go through Google's choice screen (`gateway.go:95-96`), and that the `web` channel from the app must **"Never [be] enable[d] in staging/production: Diamonds sold this way are not reported to Google Play"** (`.../datasources/demo_direct_razorpay_billing.dart:15-19`).
  - Project notes record the Razorpay tab as live on prod builds, with "Play policy risk … `RAZORPAY_ENABLED=false` is the off switch".
  - **Failure scenario:** Play review rejects the production release, or enforcement suspends the app. It is a *personal* developer account, so the whole business depends on it.
  - Classification: implemented; policy compliance an **unverified risk** (this audit cannot judge Google's enforcement).
- **P1-1: test purchases credit real Diamonds.**
  - The adapter parses `purchaseType` (`internal/adapters/googleplay/client.go:181,197`); the port documents "0 test (license tester)" (`ports.go:43`).
  - But `verifyPlay` never reads it (grep: no use outside the adapter), so `PlayStatePurchased` credits at once (`service.go:247-264`).
  - Licence testers are configured on the same Play app that production uses (`docs/payments/GOOGLE_PLAY_CONSOLE_MIGRATION_CHECKLIST.md:45`).
  - **Failure scenario:** a tester "buys" a ₹4,999 pack for free and spends it on a host. The host earns real Beans and withdraws real rupees, and the purchase is also booked as revenue (`PricePaise` from the catalogue).
- **P1-3: deactivated products can't be credited.**
  - `PurchasesRepo.Package` selects `where active and product_id = $1` (`internal/adapters/postgres/purchases_repo.go:56-58`).
  - Both the app verify path and the RTDN late-purchase path go through `s.pkg` (`service.go:198,422`).
  - On 10 Dec the 6 old packs were deactivated (`20261210000300_economy_v2.sql:50-51`). A purchase of an old pack that was **pending** (slow UPI inside Play) or not yet reported now fails with `product_unknown`: Google has taken the money, and Dashuri never credits it.
  - The same will happen at every future catalogue change.
- **P3: production RTDN also receives dev-app notifications** on the shared topic (`PRODUCTION_ENVIRONMENT.md`, "Production also receives dev-app notifications; unknown purchases are ignored"). That is harmless today, but noisy.

**Improvements**
- P0-1, short term: set `RAZORPAY_WEB_CHECKOUT_ENABLED=false` on prod and hide the in-app Razorpay tab (the Play tab stays). Keep Razorpay on the web app (#35), and use the `play_user_choice` channel once enrolled (#21). **S** (config + build); depends on the founder's decision.
- P1-1: in `verifyPlay`, if `PurchaseType != nil && *PurchaseType == 0` and env is production, credit to a flagged "test" state, or refuse with an audit entry. **S.**
- P1-3: look the product up **regardless of `active`** for verification, RTDN and recovery; keep `active` only for listing and new orders. **S.**

### Area 8: Video-call lifecycle (`calls`, `adapters/stream`)
**Implementation**
- Phases and transitions; per-second billing from the provider timeline plus stale presence (`internal/modules/calls/settle.go:75-158`).
- One transaction locks the call, computes billable seconds, charges `min(due, reserved, balance)` (`timeline.go:123-135`), posts the ledger entry, records the settlement, closes the reservation and writes XP. Terminal calls are idempotent (`settle.go:24-73`).
- The reservation is extended in 120 s windows (`module.go:45`, `settle.go:256-262`).
- Timeouts: ring 30 s, connect 45 s, stale 90 s (`module.go:41-45`).
- Stream webhooks are HMAC-verified in constant time (`internal/adapters/stream/stream.go:274-277`).
- Evaluation runs on every presence check-in (`presence.go:170`), on sweeps every 5 s while there is API traffic (`jobs/tick.go:21`) and on the 1-minute tick.

**Assessment:** **implemented and verified** (`calls_integration_test.go`, `session_beans_test.go`; QA 9 Dec).

**Weaknesses**
- **P3: the charge is capped by the reservation.** If no check-in, sweep or tick happens for more than ~60 s while active (for example both apps backgrounded and no API traffic), the billable time can exceed the reservation. The customer is then under-charged, in their favour; Dashuri loses a little revenue and the ledger stays balanced. *Unverified risk*; it needs a pathological gap.
- **P3:** Stream user tokens are valid for 1 h (`docs/mvp/api/calls_hosts_moderation.md:33`). Whether the app refreshes credentials on calls longer than 1 h was not verified.

### Area 9: Host earnings and payouts (`payouts`, `hosts`)
**Implementation**
- A withdrawal needs: the minimum (₹500 in Beans), an active approved host, the Verified badge and a verified payout method (`internal/modules/payouts/service.go:250-295`).
- The 5% fee is computed from rules (`economy/rules.go:145-147`).
- One open withdrawal at a time (`ErrOpenWithdrawal`).
- Approval re-runs the eligibility check (`service.go:361-383`).
- Manual settlement (`manual.go:60-120`): only for the manual provider; a **UTR already used on another payout is refused**; the state machine refuses double settlement.
- The fee is booked to `sys_bean_payout_fee` (`ledger.go:45-47`, migration `20261210000200`).
- Bank details are sealed with AES-GCM.
- Holds are released hourly by `release-bean-holds`.

**Assessment:** **implemented and verified** (`money_payouts_integration_test.go`, `money_manual_payouts_integration_test.go`; payouts live 10 Dec per notes). The `payouts` package has **no in-package unit tests** (0 lines); coverage comes from integration tests only.

**Weaknesses**
- **P1-4: payout review shows no fraud signals.**
  - The reviewer sees only the withdrawal, attempts, audit and Bean balances (`payouts/admin.go:84-91`). `riskCheck` checks account state only (`service.go:361-383`).
  - The founder decided hosts are never clawed back. That means **payout review is the only control** against a colluding customer and host who spend Diamonds and then self-refund: a Play refund inside 48 h, or a card chargeback.
  - Under V2 the colluding pair extracts about 15–16% of each refunded rupee (0.6 B/D × 63 D/₹ × 85% ÷ 200 B/₹ ≈ ₹0.16, less the 5% fee). It repeats with no limit.
  - Classification: *missing*.
- **P2: one staff member.** Dual control on ledger adjustments needs a second person (`admin_repo.go`, `ErrOwnAccount`). With the founder as the only staff member, manual adjustments cannot be approved. That is safe (fail closed), but means no corrections are possible without adding staff.
- **P3: no unit tests** in `internal/modules/payouts` (logic is covered only through the Postgres integration suite).

**Improvements**
- On the withdrawal detail page, show:
  - (a) Beans earned from customers who have a reversed purchase or a recorded shortfall;
  - (b) the share of earnings from the top 1–3 customers;
  - (c) account age;
  - (d) a shared payout VPA or bank account across hosts.
- Flag the request; do **not** claw back. **M**; uses existing tables (purchase reversals, settlements, gift transactions).

### Area 10: Realtime and presence
**Implementation**
- Supabase Realtime **private** broadcast channels `user:<id>` and `call:<id>`, one shared join per topic (`supabase_realtime_gateway.dart:24-95`). Events are hints only ("wallet.updated … never a balance", `calls/settle.go:13-15`), and the client re-reads over REST.
- Presence: call check-ins (`20261205000100_call_presence.sql`, `20261207000300_call_presence_away.sql`) and host heartbeats with the `mark-offline-hosts` job (every minute).

**Assessment:** the "hint, then re-read" design is correct and keeps money off the socket. Verified in QA.

**Weaknesses**
- **P1 (folded into P0-2): connection quota.** Each open app holds one Realtime connection. The Free plan's concurrent-connection quota caps how many users can be online at once. This is an **unverified risk**: the quota figure is from Supabase's public pricing, not from the repo, and was not measured.

### Area 11: Background jobs
**Implementation**
- **24 registered production jobs**:
  - `calls.go`, `money.go`, `identity.go`, `reels.go`, `platform.go`, `favourites.go`, `arrival_photos.go`, `host_verification.go`;
  - schedules from `every 1 min` to `daily 04:00`.
- Cloud Scheduler sends an OIDC-verified `POST /internal/jobs/tick` every minute (`jobs/tick.go:35-75`; issuer, audience and service-account email checked, `adapters/googleplay/push.go:66-94`).
- Claims go to `platform.job_runs`; a panic is contained per job (`runner.go`, `runSafely`); there is a tick budget of 2 min.

**Assessment:** a good, cheap design. Verified ("all 22 jobs OK" on 1 Dec per `PRODUCTION_ENVIRONMENT.md`; there are 24 now).

**Weaknesses**
- **P1-5: no absence alert.** If the scheduler job is paused or deleted, or its service account loses `run.invoker`, nothing logs at ERROR. The email policy only matches ERROR logs (`prod-alerts-setup.sh:114-120`), and the uptime check hits `/readyz`, not the jobs.
  - **Failure scenario:** Beans never leave hold; Razorpay orders aren't re-polled; reconciliations, purges and account deletions stop. Nobody notices for days.
  - Note that call settlement still works through the request sweeps and presence.
- **P3: docs miscount the jobs.**
  - `DASHURI_COMPLETE_OVERVIEW.md` §6.4 says 28 jobs and lists "daily, fast and ten-minute housekeeping groups · panic check". Those four (`a-daily`, `b-fast`, `c-ten`, `d-panics`) exist only in `internal/jobs/runner_test.go:87-90`.
  - `poll-cashfree-orders` still runs every 10 min against a retired rail.
- **P2:** see the job-overlap item in Area 3.

**Improvements**
- A Cloud Monitoring metric-absence alert on the `"jobs tick"` log line, or on Cloud Scheduler `job/attempt_count`, for 15 minutes. **S**; about $0.10/month.
- Expose `platform.job_runs` (last_ok, failures, last_started_at) on the admin dashboard. **S.**

### Area 12: Remote config and feature flags
**Implementation**
- Server: env flags in `internal/platform/config/config.go` (`PAYOUTS_ENABLED`, `RAZORPAY_ENABLED`, `RAZORPAY_WEB_CHECKOUT_ENABLED`, `GIFTS_ENABLED`, `REELS_ENABLED`, …), with dependency checks (`config.go:355-391`).
- Client: compile-time `dart-define` JSON (`apps/mobile/config/*.example.json`).
- The server tells the client which payment rails exist (`purchases/service.go:101-113`).

**Assessment:** *partial.* The server-side kill switches for money are good. Client features need a release to change.

**Weaknesses**
- **P2:** no runtime remote config or minimum-version gate (Area 2).
- **P2:** changing a server flag means a new Cloud Run revision through a manual deploy (Area 21).

**Improvements:** the `GET /v1/app/config` endpoint from Area 2, backed by env or a small `platform.settings` table. **M.** No third-party Remote Config is needed.

### Area 13: Authentication and authorization
**Implementation**
- App sign-in:
  - the Firebase phone ID token is verified (RS256, audience, issuer, exp, iat, `auth_time`, provider = phone, phone claim; `internal/adapters/firebase/*.go`);
  - it is exchanged for a Supabase session by setting a fresh random password and signing in (`internal/adapters/supabase/authadmin.go:52-100`);
  - API requests are verified against JWKS, and roles and status are loaded **from our DB on every request**; suspended or banned accounts are refused (`internal/platform/auth/auth.go:113-147`).
- Staff sign-in:
  - email + password + TOTP, with lockout after failures, TOTP replay protection and 12 h sessions (`internal/modules/staff/service.go:29-53,183-214`);
  - `/v1/admin/*` accepts **only** staff sessions (`staff/http.go:24-35`, `app/app.go:58-62`).
- SMS abuse: 3 per number per IST day, enforced by Firebase's `beforeSmsSent` hook → `/internal/auth/before-sms` (OIDC) (`phoneauth/service.go:118-150`, `infrastructure/firebase-functions/hook.js`).

**Assessment:** **implemented and verified.** This is a strong design: authorization never trusts client claims, and app and staff identities are separate.

**Weaknesses**
- **P2: the hook fails open** (`hook.js` header: "a timeout or a network error → send anyway"). That is deliberate and documented; Firebase's project SMS cap is the backstop. The SMS cap value lives in the Firebase console and is not in the repo (*unverified*).
- **P2: the Play reviewer test number has unlimited OTP on prod** (`OTP_UNLIMITED_NUMBERS`, per project notes), with a removal plan "after Google approves". *Documented only.* A fixed test code on prod is a standing credential.
- **P3:** a Firebase ID token can be exchanged more than once within its 1 h life. Each exchange rotates the Supabase password, so this only re-issues a session for the same verified phone. Low risk.

### Area 14: Security and privacy
**Implementation**
- DB deny-by-default (Area 4).
- Secrets live in Secret Manager and are typed with hidden input (`scripts/prod-secret.sh`); no secrets are tracked in git (verified: no key/keystore/service-account files in `git ls-files`).
- Phone numbers are hashed for counters, and logs show only the last 4 digits (`phoneauth/service.go:57-60,73`).
- Bank details are AES-GCM sealed; location is city only; evidence is purged at 180 days.
- CORS allow-list (`platform/httpx/cors_test.go`).
- Admin hosting headers: X-Frame-Options DENY, nosniff, no-referrer, HSTS, Permissions-Policy (`apps/admin/firebase.json`).

**Assessment:** good.

**Weaknesses**
- **P2: the admin console has no Content-Security-Policy, and keeps the staff session token in `localStorage`** (`apps/admin/src/auth/AuthContext.tsx:56,142`). React escapes output and no `dangerouslySetInnerHTML` was found, so XSS risk is low. But one injected script would get a 12-hour staff (owner) token: refunds, payouts, staff management.
- **P2: the security review is older than the money features.** `docs/release/PRODUCTION_SECURITY_REVIEW.md` covers the MVP; payouts (10 Dec), staff accounts (8 Dec) and Economy V2 came later. I found no new defects in them, but there is no recorded re-review. *Partial.*

**Improvements**
- Add a strict CSP to `firebase.json`: `default-src 'self'; connect-src <api origin>; frame-ancestors 'none'`. **S.**
- Optionally shorten owner sessions to 4 h. **S.**

### Area 15: Moderation and safety
**Implementation**
- Text filter for contact details and rude words (`modules/textfilter`).
- AI image/video checks through Stream moderation (`adapters/streammod`); Sightengine is optional.
- 5-strike suspension (`20261204000100_moderation_strikes.sql`, `postgres/strikes_repo.go`).
- Reports, blocks, appeals and grievances (`modules/safety`, `20261122000100_grievances.sql`).
- Reels wait for staff approval when no AI check is configured.
- Staff cannot act on their own content (`ErrOwnAccount`, "security review finding 5").

**Assessment:** implemented and verified (tests in `moderation`, `textfilter`, `reels`; Stream live check on prod per notes).

**Weaknesses**
- **P1-4** (financial-fraud angle), see Area 9.
- **P2: a single moderator.** With one staff member, the Reels approval and Verified-badge queues have no backup reviewer. This is operational and *unverified* against launch volume.

### Area 16: Reels and media
**Implementation**
- Presigned R2 upload, size and duration limits checked server-side during processing (`modules/reels/dto.go:104-106`, `moderation.go:200`).
- Cloud Run ffmpeg job; processing claims use `SKIP LOCKED` plus a lease and an attempt cap.
- Purge and reconcile jobs (`jobs/reels.go`).

**Assessment:** implemented and verified (1,263 Go test lines; Reels live 7 Dec per notes).

**Weaknesses**
- **P3: the presigned PUT does not bind content length.** An oversized object lands in R2 before processing rejects it; the purge job removes it later. The cost exposure is small at the daily upload limit.
- **P2: R2 media is not backed up** (Area 23).

### Area 17: Admin app (`apps/admin`)
**Implementation**
- React 18, Vite and TypeScript, on Firebase Hosting. 63 Vitest tests pass.
- Staff-only API surface. Finance pages cover refunds, reconciliation, payouts with UTR entry, adjustments and the audit log.

**Assessment:** verified.

**Weaknesses**
- **P2:** CSP and token storage (Area 14).
- **P2: admin tests are not in CI** (Area 20).
- **P3:** `apps/admin/firebase-debug.log` sits untracked in the tree (already kept out of commits by the standing rule). Add it to `.gitignore`.

### Area 18: API design (`api/openapi/dashuri.v1.yaml`)
**Implementation**
- 175 operations in the spec, against **186 server routes** under `/v1` and `/internal` in code. My count is 201 matches minus 15 Razorpay *client* paths.
- Problem-type errors; Idempotency-Key on money calls (`platform/idempotency`).
- The contract test checks that every spec route is mounted and returns 401 without a token (`backend/internal/app/app_test.go:25-65`).

**Assessment:** good conventions.

**Weaknesses**
- **P2: the contract test runs one way only** (spec → code). About 13 server routes are **not in the spec**:
  - `/v1/staff/auth/*` (5);
  - `/v1/admin/staff*` (4);
  - `/v1/admin/ledger/adjustments/{id}/approve|reject`;
  - `/v1/admin/profiles/{userId}`;
  - `/internal/auth/before-sms`.
  - Admin-only money routes are exactly the ones that should be documented.
- **P3:** `/healthz` and `/readyz` are in the spec, not in a route table. That is fine.

**Improvements:** add the reverse check (every `/v1/` route registered on the mux must appear in the spec). **S.**

### Area 19: Test coverage and quality
- Go:
  - unit + race: 42 packages;
  - integration: 43 packages on real Postgres as the least-privilege role, covering refunds during live calls, double refunds, the UTR guard, release starvation, V2 rules, user-choice billing and Cashfree.
- Flutter: 1,621. Admin: 63. SQL invariants: 39. Firebase hook: `hook.test.js`.
- **Gaps:**
  - no coverage measurement in CI;
  - `payouts` and `purchases` have almost no package-level unit tests (0 and 57 lines) and rely on integration tests that **CI does not run** (P1-6);
  - no end-to-end test against Stream, Razorpay test mode or Play (manual two-phone QA only).

**Assessment:** high quality where it runs; the gap is where it runs (Area 20).

### Area 20: CI/CD
**Implementation:** `.github/workflows/validate.yml` runs `scripts/validate.sh` on pushes and PRs: Dart, Flutter, Go vet/race/build and migrations on Postgres 17. It is free (public repo).

**Weaknesses**
- **P1-6:** the workflow header says outright: "Not run here: Go integration tests (they need the local Supabase stack…)" (`validate.yml:5-6`). Those are the tests that prove money correctness. In fact `scripts/test-backend-integration.sh` needs only `initdb`/`pg_ctl`/`psql` with `supabase/tests/stubs.sql`, the same Postgres 17 that CI already installs (`validate.yml:45-50`), so the stated reason no longer holds.
- **P2:** admin (Vitest + `tsc`), `apps/web` and `infrastructure/firebase-functions` tests are not in CI.
- **P2: no CD.** Builds and deploys are manual `gcloud` commands run in assistant sessions (`DASHURI_COMPLETE_OVERVIEW.md` §13). There is no scripted, repeatable deploy and no gate tying a deploy to a green CI run.

**Improvements**
- Add `./scripts/test-backend-integration.sh` and `(cd apps/admin && npm ci && npx vitest run && npx tsc --noEmit)` to `validate.sh` or the workflow. **S**; free.
- Add `scripts/prod-deploy.sh` that checks CI is green for the commit, builds, deploys with `--no-traffic --tag`, smoke-tests and prints the traffic command. **M.**

### Area 21: Production infrastructure
**Implementation:** documented in `docs/release/PRODUCTION_ENVIRONMENT.md`:
- GCP `dashuri-prod`;
- Cloud Run min 0 / max 2, 256 MiB, request-based CPU;
- Supabase `qrexseposyzqzjpyxslv` on the **Free plan**;
- Secret Manager; Artifact Registry; Scheduler;
- Direct VPC egress + Cloud NAT + a static IP for Razorpay (per notes).

**Weaknesses**
- **P0-2: Supabase Free in production.**
  - `PRODUCTION_ENVIRONMENT.md` table: "dashuri-prod … Mumbai, free plan".
  - The repo's own cost analysis says: "**Supabase Pro in production (₹2,225/month). The Free plan's 7-day pause and hard restriction are not acceptable for a paid product**" (`docs/dashuri_monetization_math.md:180`; also `:160`, `:842`).
  - Consequences:
    - no PITR (`BACKUPS_AND_ALERTS.md`: "The free Supabase plan has no point-in-time restore");
    - a 0.5 GB database cap;
    - service **restricted** rather than billed when a quota is exceeded (`monetization_math.md:160`);
    - Realtime connection limits (Area 10).
  - The 7-day idle pause is unlikely while the per-minute tick runs.
  - Classification: *partial*; it works, but it is below the bar the repo set for itself.
- **P1-7: configuration drift.**
  - `infrastructure/cloudrun/api.service.yaml` still says `minScale: "1"`, `memory: 512Mi`, `PAYOUTS_ENABLED "false"` and `RAZORPAY_ENABLED "false"`.
  - Production is documented as min 0, 256 MiB, payouts on and Razorpay live.
  - About 40 env vars, the secret bindings, the NAT/IP, the scheduler and the RTDN subscription exist only in the live project.
  - **Failure scenario:** a lost revision or project, or a rebuild in a new project, has to be reverse-engineered from notes.
- **P2: the Cloud NAT + static IP cost is not recorded** (project notes: "billed monthly, cost unverified").

**Improvements**
- Founder decision: Supabase Pro for `dashuri-prod`, ₹2,225/month (per the repo's estimate; verify the current price). That gives daily backups plus a PITR option, no hard restriction and higher Realtime limits. **S.**
- Export the live service with `gcloud run services describe --format export`, commit it with secrets redacted, and deploy from it. **S–M.**

### Area 22: Monitoring and alerting
**Implementation**
- Uptime check on `/readyz` (pings the DB, `app/app.go:97-105`) from 3 regions; an email on 2+ failing.
- An email on any ERROR log from the API, jobs or scheduler (`scripts/prod-alerts-setup.sh:87-120`).
- Cost about $0.20/month.

**Assessment:** a good minimum.

**Weaknesses**
- **P1-2:** reconciliation discrepancies aren't alerted (Area 6).
- **P1-5:** no absence alert for jobs (Area 11).
- **P2: no business alerts.** Nothing alerts on:
  - withdrawals waiting more than N days;
  - an open Razorpay dispute with a `respond_by` deadline (recorded in the audit log only, `gateway.go:698-701`);
  - a Play alternative-billing report overdue (recorded as a finding only).
- **P3:** no latency/5xx-rate SLO alert. One ERROR email per 30 min is enough at this scale.

### Area 23: Backup and disaster recovery
**Implementation**
- Nightly `pg_dump` at 03:00 IST to `gs://dashuri-prod-db-backups`, kept 30 days; the writer cannot read or delete backups; a read-only `backup_reader` role.
- The restore script refuses non-empty targets and loads in one transaction (`scripts/db-restore.sh`).
- A drill restored into the local stack with row counts matching (`BACKUPS_AND_ALERTS.md`).

**Assessment:** better than most early products. Database backup: *implemented, partially verified*.

**Weaknesses**
- **P0-2: RPO is about 24 h.** A failure at 02:59 loses a day of purchases, settlements, gifts and payout UTRs. Razorpay and Play credits can be rebuilt from the providers through reconciliation; **call settlements, gifts and manual payout records cannot**.
- **P1: Storage files are not backed up.** That covers photos, verification evidence and arrival photos ("Not included: Photo/video files in Supabase Storage", `BACKUPS_AND_ALERTS.md`), and the R2 Reels media.
- **P2: restore into a hosted Supabase project is untested** ("Not yet tested", same doc).
- **P2: the backups sit in the same GCP project** as production. Losing the project or billing account loses the backups.
- **P2:** no written RTO and no end-to-end runbook for losing the Cloud Run config (P1-7).

**Improvements**
- Supabase Pro (P0-2).
- A weekly `gsutil rsync` or `rclone` of the Storage buckets into the backup bucket (free-tier sized). **S.**
- A copy of the nightly dump to a second location (for example a separate GCP project, or the founder's Google Drive). **S.**
- One hosted restore drill into a temporary free project. **S**; free.

### Area 24: Cost efficiency
**Implementation:**
- min-0 Cloud Run (the tick keeps one instance warm);
- Postgres-based coordination instead of Redis;
- free tiers for Scheduler, uptime checks and CI;
- R2 plus your own ffmpeg instead of Mux;
- backups about ₹25/month; alerts about $0.20/month.

**Assessment:** excellent. Nothing in the repo or the measured load justifies Redis, Kafka, Kubernetes or microservices. **Keep the stack.**

**Weaknesses / items**
- **P2:** the Cloud NAT + static IP cost is unrecorded (Area 21). Note it in the cost doc after one billing cycle.
- **P2:** the one recommended spend is Supabase Pro (P0-2), about ₹2,225/month per the repo's own estimate. Everything else in this audit is free.
- **P3:** retired code that still runs costs cycles: `poll-cashfree-orders` every 10 min (Area 25).

### Area 25: Technical debt
| Item | Evidence | Status | Severity |
|---|---|---|---|
| Cashfree adapter, routes and job (rail rejected) | `adapters/cashfree`, `purchases/service.go:543-803`, `jobs/money.go:34` | Deprecated, still wired | P3 |
| Mux adapter (replaced by R2) | `adapters/mux` | Deprecated | P3 |
| `packages/features/free_call` (empty) | directory listing | Deprecated | P3 |
| `spikes/` holds a copy of migrations (`spikes/auth-phase0/supabase/migrations/…`) | grep | Deprecated | P3 |
| Bean clawback template with no caller | `ledger/templates.go:132` | Deprecated by decision | P3 |
| Docs out of date: "28 jobs", "ratelimit (Postgres)" (it is in-memory, `ratelimit.go:1-7`), `api.service.yaml` | overview §6.1, §6.4 | Documentation drift | P3 |
| UNRESOLVED markers in rules | `economy/rules.go:42,60,78,96` | Decision pending | P2 |
| OpenAPI one-way contract | Area 18 | Partial | P2 |
| ₹1 test pack still active | `20261210000300_economy_v2.sql:63` | Documented only | P2 |

---

## 4. Items checked and found sound (no action)
- Ledger posting, idempotent replay and replay-conflict detection; DB-level balance and append-only enforcement.
- Charges capped by reservation and balance; refunds never take reserved Diamonds (`purchases_repo.go:254-262`); gifts respect live-call reservations (`gifts/rules.go`, `available := … - st.Reserved`).
- Razorpay never credits on the client callback or the webhook payload alone; exact-amount only; duplicate captures audited.
- The Play token is bound to the account (obfuscated id) and credited once.
- Staff cannot refund their own purchase (`gateway.go`, `own_order`) or adjust their own account.
- `/v1/admin/*` accepts staff sessions only.
- Webhook and scheduler OIDC checks: issuer, audience, email, `email_verified`.
- Client IP is taken from the last `X-Forwarded-For` hop (the right choice on Cloud Run), so per-IP limits can't be spoofed.

---

## 5. Proposed remediation order

Each step needs the founder's approval first. Nothing here has been implemented.

| Order | Item | Why first | Size | Cost | Needs |
|---|---|---|---|---|---|
| 1 | **P0-1** turn off in-app direct Razorpay (`RAZORPAY_WEB_CHECKOUT_ENABLED=false` on prod) and hide the tab in the next build; Razorpay stays on the web app; in-app Razorpay later through `play_user_choice` | Protects the Play account before any production release | S | free | Founder decision; deploy + build |
| 2 | **P1-1** treat Play `purchaseType=0` as test (no real credit in production) | Closes free-money → payout path | S | free | Backend deploy |
| 3 | **P1-3** credit verified Play purchases of inactive products | Customers already charged | S | free | Backend deploy |
| 4 | **P1-2 + P1-5** ERROR-level reconciliation findings + job-absence alert | Silent money problems become emails | S | ~$0.10/mo | Backend deploy + one alert policy |
| 5 | **P1-6** integration + admin tests in CI | Every later fix is proven automatically | S | free | Commit only |
| 6 | **P0-2** Supabase Pro for prod + Storage file backup + off-project backup copy + one hosted restore drill | Cuts RPO from about 24 h, removes the hard quotas | S | ~₹2,225/mo (verify) | Founder approval of spend |
| 7 | **P1-4** fraud signals on the withdrawal review page | Only control under the no-clawback decision | M | free | Backend + console deploy |
| 8 | **P1-7** export and commit Cloud Run config; scripted deploy with CI gate | Repeatable recovery | S–M | free | — |
| 9 | P2 batch: admin CSP, job lease, limiter eviction, OpenAPI reverse check, min-version endpoint, business alerts, record XP thresholds, hide ₹1 pack, remove reviewer number after approval | Hardening | S each | free | — |
| 10 | P3 batch: remove Cashfree/Mux/free_call/spikes, fix docs, payouts unit tests, R2 content-length | Maintainability | S each | free | — |

Steps 1–5 are all small, free and independent, so they could ship as one backend revision plus one app build. Step 6 is the only spend.

---

## 6. Implementation status (10 Dec 2026, founder approved steps 1–5)

Steps 1–5 were committed locally as `33b4953` (not pushed, not deployed). The final review below (§7) added fixes on top; they are uncommitted.

| Step | Change | Evidence |
|---|---|---|
| 1 (P0-1) | Store builds (staging, production) never show the in-app direct Razorpay tab, even if the server offers `direct_checkout`; development builds keep it for testing | `purchases_repository_impl.dart` (`directCheckout`), `purchases_module.dart`, `apps/mobile/lib/app/di/injector.dart`; tests in `purchases_data_test.dart` |
| 1 (server) | **Not done:** setting `RAZORPAY_WEB_CHECKOUT_ENABLED=false` on prod is a production change waiting for the founder's word. It also closes `channel: web` for the web app (#35, not hosted yet) | — |
| 2 (P1-1) | Play licence-tester purchases (`purchaseType` 0) are recorded as rejected, consumed and **not credited** in production; `PLAY_CREDIT_TEST_PURCHASES=true` allows a supervised test; error `test_purchase_not_credited` | `purchases/service.go` (`IsTestPurchase`, `refuseTestPurchase`), `config.go` (`CreditTestPurchasesByDefault`), OpenAPI, app copy; tests `TestPlayTestPurchaseNotCreditedUnlessAllowed`, `TestPlayTestPurchasesCreditedOnlyOutsideProduction` |
| 3 (P1-3) | Play verification and RTDN find retired packs (`PackageIncludingInactive`); listing and new orders still need an active pack | `purchases/service.go` (`playPkg`), `postgres/purchases_repo.go`; test `TestPlayPurchaseOfRetiredPackStillCredited` |
| 4 (P1-2) | New reconciliation findings (payments, payouts) and "payment after order closed" log at ERROR, so the existing error alert emails them; each open finding emails once | `jobs/money.go` (`logRecon`), `ReconReport.NewFindings` in `purchases/reconcile.go` and `payouts/admin.go`, `purchases/gateway.go` |
| 4 (P1-5) | The tick logs "jobs tick" on every call; `scripts/prod-alerts-setup.sh` adds log metric `dashuri_jobs_tick` and policy "Dashuri jobs tick stopped" (no tick for 15 min, about $0.10/month). **The script has not been run** | `jobs/tick.go`, `scripts/prod-alerts-setup.sh` |
| 5 (P1-6) | `validate.sh` (and so CI) now also runs the Go integration suite, admin type check + tests and the SMS hook tests; the workflow sets up Node 22 | `scripts/validate.sh`, `.github/workflows/validate.yml` |

## 7. Final security and regression review (10 Dec 2026)

Founder's ten checks, verified against the code and tests. Four gaps were found and fixed (marked **Fixed**). Nothing was committed, pushed or deployed; no production setting was changed; `scripts/prod-alerts-setup.sh` was not run.

| # | Check | Result | Evidence |
|---|---|---|---|
| 1 | `PLAY_CREDIT_TEST_PURCHASES` false in production, cannot be switched on by an ordinary override | **Fixed.** The default was already false in production, but the env var could turn it on. `Config.Validate` now refuses `PLAY_CREDIT_TEST_PURCHASES=true` when `DASHURI_ENV=production`: the server will not start, so Cloud Run keeps serving the old revision. A missing `DASHURI_ENV` already means production. | `config.go` (`Validate`), `TestPlayTestPurchasesCreditedOnlyOutsideProduction` |
| 2 | Test purchases cannot become withdrawable Beans | Pass. The refusal comes before any ledger write. It covers the app report, the app's retry, and a pending test purchase completed later by RTDN (twice). Beans come only from spending Diamonds, so no Diamonds means no Beans. Every Play credit goes through `verifyPlay`; the other two `CreditPurchase` callers are Razorpay and Cashfree. | `TestPlayTestPurchaseNotCreditedUnlessAllowed` (late RTDN case added) |
| 3 | Retired packs: history verifiable, no new purchases | **Fixed.** A new purchase token for a retired pack was accepted. A crafted client could buy an old product still active in Play Console. Now a retired pack is credited only for a token the server already holds (reported while the pack sold). An unknown token is refused, recorded nowhere and left unacknowledged, so Google refunds it within 3 days. Already-credited purchases are unaffected. | `service.go` (`VerifyGooglePlayPurchase`, `Package.Active`), `TestPlayPurchaseOfRetiredPackStillCredited` |
| 4 | Duplicate and late notifications are idempotent | Pass. A duplicate RTDN and an app retry after a late credit credit exactly once (4000, not 8000). A duplicate RTDN for a test purchase stays rejected. Existing tests are unchanged: token-hash uniqueness, `credited` short-circuit, and `TestPlayPendingPurchaseNotCreditedUntilRTDN`. | retired-pack and test-purchase tests |
| 5 | Reconciliation alerts only for new problems | Pass, now tested. `finance.reconciliation_items` has a unique open-finding index (`on conflict ... where resolved_at is null do nothing`), so `NewFindings` counts only inserted rows. The first run logs ERROR; a rerun with the same open finding logs INFO. | partial-refund test (asserts first run ≥ 1 new, second run 0), `TestLogReconSeverity` |
| 6 | Email delivery failures logged and observable | Partly. The backend sends no email. All alert emails are sent by Google Cloud Monitoring, which records each incident in Monitoring → Alerting even when an email is not delivered. Google gives no delivery-failure log for email channels. See remaining risks. | code search: no SMTP or email sender in `backend/` |
| 7 | Heartbeat detects missing triggers after 15 min | Pass in code; not run against production. Every authenticated tick logs `jobs tick` (`message` key), including ticks where nothing was due. Rejected calls do not log it, so forged calls cannot mask an outage. The metric `dashuri_jobs_tick` counts those lines. The policy uses `conditionAbsent` for 900 s, summed across revisions so a deploy does not trigger it. Expect the email 15–20 min after the last tick. | `TestTickHeartbeatLogged`; `prod-alerts-setup.sh` |
| 8 | Alert script safe to run twice | Pass. Channel, uptime check, log metric and every policy are looked up first and created only when missing. **Run order matters:** run it only after deploying a backend at or after `33b4953`. Older revisions log `jobs tick` only when a job ran, which would raise a false alarm. This is now noted in the script header. | `prod-alerts-setup.sh` |
| 9 | CI runs the Postgres financial suite, Admin tests and SMS hook tests | **Fixed.** The suites were added, but a runner without `initdb` or `npm` would have skipped them silently. `validate.sh` now fails in CI (`CI=true`) instead of skipping. The workflow installs Postgres 17 and Node 22. **Not yet seen on GitHub:** this needs a push. | `scripts/validate.sh`, `.github/workflows/validate.yml` |
| 10 | Razorpay tab unavailable in staging and production builds, even when the server offers it | **Fixed** (defence in depth). This was already off for the staging and production environments. However, a build made without `--dart-define-from-file` defaults to `development`. A release build now never offers it (`!kReleaseMode`). If the tab is off, the repository drops the server's `direct_checkout`, and the purchase screen refuses a direct purchase (`rail_disabled`). | `injector.dart`, `purchases_data_test.dart`, `purchase_bloc.dart` `_onDirectSelected` |

**Diff checks.**
- No keys, tokens, passwords or private keys in the unpushed commits or the working tree.
- No env files, `config/*.json`, Cloud Run or Cloud Build files changed.
- `Package.resolved` (two iOS files) and `apps/admin/firebase-debug.log` stay out of every commit.

**Remaining risks.**
1. The Play Console status of the retired V1 products: deactivate them in Play Console, so Google itself stops selling them. The server now refuses them either way.
2. Alert email delivery is not monitored. Adding a second free notification channel (Cloud Monitoring mobile app push) would cover a lost email.
3. CI runs after a push to `main`; it does not gate direct pushes. Running `scripts/validate.sh` locally before each push stays the gate.
4. The absence alert, the ERROR-level recon emails and the test-purchase refusal are proven only in local tests. They need the backend deploy plus one real tick-pause check to be proven on production.
5. Server half of P0-1: `RAZORPAY_WEB_CHECKOUT_ENABLED` is still on in production. Store builds of the new app hide the tab, but the old app (+31) in users' hands still shows it until they update.


**Verification run (10 Dec 2026, after the review fixes).** `scripts/validate.sh` passed end to end, exit 0:
- Dart format, analysis and dependency rules.
- 1,622 Dart/Flutter tests.
- Go format and vet; race tests in 42 packages; build.
- Database migrations on Postgres 17.
- Go integration suite (43 packages, real Postgres, `api_service` role).
- Admin console type check and 63 tests.
- SMS hook tests (3).
