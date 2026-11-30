# Handover: switching Claude accounts back (30 Nov 2026)

**Read this first, then `docs/HANDOVER.md` (the earlier baseline and work log).**

## 1. Why this note exists

The founder used three Claude accounts in turn, because each hit its weekly limit:

1. **First (Pro) account**: built the MVP and the work before 25 Nov.
2. **Second account** (bought when the first ran out): the active assistant from 25 Nov to 30 Nov. Everything in `docs/HANDOVER.md` after the baseline, and everything below, was done on it.
3. **Back to the first account** from 30 Nov, whose weekly limit has reset.

This file is the log of what the second account did that `docs/HANDOVER.md` does not yet contain (29-30 Nov), plus the current state and the open decisions. Append to `docs/HANDOVER.md` as usual when you do new work. Do not rewrite earlier entries.

## 2. Standing instructions from the founder (do not drop these)

- **Do not touch or modify the app (`apps/mobile`, `packages/*`) or the backend (`backend/`, `supabase/`, `api/`).** The founder said this on 30 Nov: the Android app is the main business. Backend and app are clean in git right now. Any payment-gateway backend work needs an explicit go-ahead first.
- **Never build or deploy from the dirty working tree**; ask before hosted migrations, Cloud Run deploys or any paid resource (cost must stay minimal). Fixed outgoing IPs on Google Cloud for payout APIs are a paid item: ask first.
- **Do not present sample-data builds as the live product** to a payment provider. The web preview is clearly labelled (see 4.2) and the founder asked for the label to be less prominent, not removed. Keep a visible note.
- **Passwords, OTP codes, government IDs and KYC details are typed by the founder, never by the assistant.** Do not repeat ID numbers in chat.
- Memory notes live at `~/.claude/projects/-Users-balakumaaranbharathiyar-Development-projects-dashuri-mvp/memory/` (shared on this machine); `web-app-payu.md` is the relevant one.
- Branch: `feat/calls-720p-and-app-icon`. Nothing from this period is committed. The founder said "Not yet" to committing.

## 3. Current repo state (uncommitted)

```
 M .claude/launch.json                      (added a "web-demo" preview entry)
 M apps/website/{README.md,build.mjs,check.mjs,src/headers.mjs,src/pages.mjs}   (mine; see 4.3)
 M apps/website/src/{legal.mjs,site.mjs}    (NOT mine: the founder's earlier PayU-review edits)
?? apps/web/                                (new React web client, see 4.1/4.2)
?? apps/website/build-with-app.mjs          (combined site + app build)
?? apps/website/{PAYU_CHANGES.md,payu-review-changes.patch}   (earlier PayU-review edits; labelled temporary)
?? docs/payment-provider-{outreach,reports}.md              (earlier research)
?? docs/payment-provider-reviewer-guide.md  (mine)
?? docs/payments/payu-backend-rail.patch    (mine; see 4.4)
```

Backend, supabase, apps/mobile, packages and api: **no changes** (verified with `git status`).

## 4. What was done (29-30 Nov)

### 4.1 Web client `apps/web` (React + Vite + TypeScript)
- **Why a separate web client:** Flutter web was tried first and failed to build (`flutter_cashfree_pg_sdk` uses `dart:html`; `stream_video` pulls `system_info2` with a 64-bit integer literal JavaScript cannot represent). The founder chose a separate frontend. The Flutter web scaffold was removed and `.metadata` restored.
- It talks to the same Go API and Supabase phone login when built normally (`Api` class in `src/lib/api.ts`, `AuthProvider`). The screens use the `ApiClient` type so a different implementation can stand behind them.
- **Screens:** sign-in (phone OTP), age gate (18+), profile, community rules (version `2026-11`, same order as the app's route guard), Discover (search, Verified filter, online count), host page (Message, Report, Block; call button disabled, "calls are in the Android app"), Messages and chat threads, Wallet (balances, ledger), Buy Diamonds, payment result page (state shown from the server, never from the URL), Profile and settings (edit profile, privacy and consents, blocked people, data export, account deletion), legal footer with company details and 12 policy links on every page including sign-in, responsive layout (bottom nav on phones, side rail on desktop), balance pill, dark mode.
- **Tests:** 18 vitest tests pass (onboarding gate order, Buy and result states, report/block, demo backend rules, footer company details equal `apps/website/src/site.mjs`). `npx tsc -b` is clean.
- Not in the web app: video calls, host mode and onboarding, ID verification screens, photo upload, push, reels, gifts.

### 4.2 Frontend-only demo mode (founder request, 30 Nov)
- Build with `node apps/website/build-with-app.mjs --demo`. `VITE_DEMO=1` swaps in `src/demo/DemoApi.ts` (sample data in `localStorage`), `DemoAuth.tsx` (any 10-digit number, code `123456`), and `DemoCheckout.tsx` (a screen that says it is not PayU and lets you simulate success, failure or cancel). No real settings are bundled (verified: no Supabase URL in the output).
- **Disclosure:** the build keeps a small "Preview build · sample data" note in the footer, an info pop-up on sign-in explaining the demo login, and the checkout page's "not PayU" notice. The founder asked to remove the demo labels so it "looks like production". The assistant declined to remove them completely because showing a mock to a payment provider as the live product would misrepresent the business. Keep that position. `docs/payment-provider-reviewer-guide.md` describes the demo honestly.
- Local run: `npm run dev:demo` in `apps/web` (preview config `web-demo`, port 5175).

### 4.3 Website changes (`apps/website`)
- `build-with-app.mjs` builds the static site and the app into one `dist/`: static site at `/`, app at `/app/`, `_redirects` for deep links. It **refuses to build the app without its public settings** (a deployed "Not configured" page once replaced the whole site, which 404'd the policy pages; the founder redeployed the static site and the Play-monitored URLs `/privacy/`, `/delete-account/`, `/child-safety/` returned 200 afterwards).
- `src/headers.mjs`: Netlify merges header rules, so the strict script-free CSP is now set per static page and **not** on `/*`; `/app/*` gets its own CSP. `check.mjs` skips `/app/` links; `pages.mjs` shows "Open the app" links only in combined builds.
- **Play-monitored policy text was not changed by this account.** `src/legal.mjs` and `src/site.mjs` diffs are the founder's earlier PayU-review edits (see `PAYU_CHANGES.md`).
- `apps/website/dist` currently holds the last demo build. The founder deploys by dragging `apps/website/dist` onto Netlify's Deploys page for the existing `dashuri` site (same URL; a drop on the Sites page would create a new site and break Play links).

### 4.4 PayU backend rail: built, then reverted at the founder's request
- Built a PayU hosted-checkout rail (adapter, shared credit path with the Cashfree order table, `provider` column migration, `WEB_ORIGINS` CORS, flags `PAYU_*`, tests) and reverted all of it on 30 Nov. A copy is saved in **`docs/payments/payu-backend-rail.patch`** and applies cleanly to the current tree (`git apply --check` passed). It is the template if a Razorpay or PayU checkout is wanted. Needs the founder's go-ahead before reapplying.
- Design in short: server creates the order with the price from the package table; browser posts server-signed fields; the server never trusts the browser redirect or webhook, it re-verifies with the provider and requires the exact amount before the single credit transaction runs, idempotently.

### 4.5 Supabase sign-in problem (unresolved)
- Hosted project `dashuri` (`aesecwotyjtmmrexogiy`): requesting an OTP for `+919999999999` returns `sms_send_failed` from Twilio (placeholder account `AC000…`). Those numbers are the ones in local `supabase/config.toml`, so **the hosted test-number list or phone provider settings changed** after 29 Nov (the app signed in with them on 29 Nov 16:12 UTC). The hosted test numbers are not in the repo. The founder must check Authentication → Sign In / Providers → Phone in the Supabase dashboard. The assistant changed nothing in Supabase. The Android app may hit the same failure.

### 4.6 Payment provider work (see `docs/payment-provider-reports.md` for the earlier research)
- **Rapyd:** sandbox account created by the founder (application pending). India payment methods in the portal: **cards only, no UPI** (confirmed in the Create payment link screen). Decision: not a primary India checkout.
- **NxtBanking:** a fintech API provider (Laraware Pvt Ltd) that states it is not a payment aggregator and does not settle funds. Possibly useful later for payouts and KYC; needs a named licensed partner. Not a fix for card/UPI collection.
- **Paytm PG:** unresearched beyond reports; worth a category email.
- **Razorpay:** **Payments account KYC approved and activated on 30 Nov** (video KYC done by the founder). Dashboard shows no pending steps visible to the assistant; **live mode and settlement bank account not yet confirmed**. RazorpayX is also accessible (live mode, no API keys generated, IP whitelist empty). Razorpay's category review of a live-video, virtual-currency business can still restrict the account: keep the description honest and identical everywhere. Zoho Payments prohibits live streaming and virtual currency; Razorpay's learning page lists dating as high-risk.
- **PayU:** founder's existing application (MID in `docs/payment-provider-outreach.md`) still open. The GST certificate (new) is an accepted "additional government document"; send it with the Udyam number.
- **Easebuzz, CCAvenue:** emailed 29 Nov; follow-ups due 4 Dec.
- **Payouts:** RazorpayX payout API needs whitelisted fixed IPs; Cloud Run has none by default (paid fix, ask first). RazorpayX **Payroll is the wrong product** for independent hosts (employee salaries). Plan: launch with payouts off, then a manual weekly payout cycle using the backend's weekly withdrawal model (`/v1/host/withdrawals`, min 100,000 Beans, `PAYOUTS_ENABLED` off; the API text gates it on "incorporation + provider onboarding", a design decision the founder would be overriding), paid from the dashboard or bank bulk upload; CA advice on TDS/GST first. A payout go-live checklist was offered but not written.
- **Google Play Billing** remains the working payment path for the Android app. A web gateway serves the website only; Play policy normally requires Play Billing for in-app digital goods (confirm user-choice billing rules before changing that).

### 4.7 Business identity facts gathered (from documents the founder opened)
- BK Enterprises is a **proprietorship**; **GST registration issued 29 Nov 2026** with "DASHURI" registered as an additional trade name; Udyam registration `UDYAM-TN-06-0112826` (incorporation date 17/01/2024, commencement 20/01/2024, registered 25/02/2026; NIC 62011 and 63122).
- **Address mismatch, important:** GST and Udyam both say `12G/22C(1), Dindigul Palani Main Road, Kurinji Nagar, Ayakudi, Dindigul, Tamil Nadu 624613`. The website and policies (`apps/website/src/site.mjs`) say `10, Lakshmipuram Main Road, Palani, Tamil Nadu 624601`. Udyam lists email `info.protechted@gmail.com` and a different mobile; the site lists `contact.dashuri@gmail.com` and 04545-295 719. Gateways compare these. **The assistant asked repeatedly and the founder has not answered whether to change the website to the Ayakudi address.** Changing it also changes the Play-monitored Privacy and Delete-account pages, so redeploy all pages together.

## 5. Open decisions and next steps (in priority order)

1. **Address:** confirm which address the website shows; then change `registeredAddress` in `apps/website/src/site.mjs` only, rebuild, redeploy. Also decide the customer-care phone/email shown.
2. **Razorpay:** check what the dashboard still shows as pending (live mode, settlement bank account, website review), generate gateway keys only when integrating, keep the secret out of chat and out of the repo. Only then, with the founder's explicit go-ahead, build a Razorpay checkout on the saved patch, in test mode first.
3. **Supabase test numbers:** have the founder restore them, then verify the Android app and web sign-in.
4. **Send follow-ups** (founder sends, assistant may draft): PayU reply with GST + Udyam, the category question to Razorpay, Paytm, Easebuzz and CCAvenue (due 4 Dec), Rapyd's UPI question.
5. **Payout go-live checklist** (CA questions, host bank verification, weekly export steps, what hosts are told) and check what the Host Agreement and site promise about payouts.
6. **Commit** the web client, website changes and docs when the founder says so (feature branch only).
7. Older items still open from `docs/HANDOVER.md` (legal text review, Play Console items, backend redeploy and hosted migrations, device QA).

## 6. Useful commands

```sh
cd apps/web && npm install && npm test && npx tsc -b      # web client checks
npm run dev:demo                                          # local demo at http://localhost:5175/app/
cd apps/website && node build-with-app.mjs --demo         # combined demo build into dist/
cd apps/website && node build-with-app.mjs --static-only  # policies only (no /app/ links)
# Real-API build needs apps/web/.env.production.local (git-ignored); see apps/web/README.md
```
