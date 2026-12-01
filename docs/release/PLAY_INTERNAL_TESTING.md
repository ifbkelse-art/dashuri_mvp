# Play Internal Testing: real-device QA on production (build 0.1.0+11)

Prepared 2 Dec 2026. Goal: install the production app **through Google Play** on two Android phones, so phone sign-in uses the real Play Integrity path (no sideloading, no reCAPTCHA fallback) and everything runs against `dashuri-prod`.

## The build

| Item | Value |
|---|---|
| Artifact | `dashuri-production-0.1.0+11.aab` (93.7 MB), built from `lib/main_production.dart` with `config/production.json` |
| SHA-256 of the file | `635228263a99451285723be8e428f77b20180117437f5baa6ee27b50efc49fb7` |
| Version | 0.1.0, version code **11** (build 8 added the Chats unread badge and the price-only call screen; build 9 added the reliable hang-up and the return to a live call; build 10 fixed build 9 stacking call screens on resume and finishes an offline hang-up in the background; build 11 adds the presence check-ins that bound call billing, backend revision 00005) (the code must be higher than anything already uploaded) |
| Signing | Upload key (alias `upload`); Play re-signs with the Play App Signing key |
| Backend / Supabase / Firebase | `dashuri-api-72063431127…run.app` / `qrexseposyzqzjpyxslv` / `dashuri-prod` (app id `1:72063431127:android:80522e4e7eb7837f6d5b92`) |
| Play Integrity project number | `72063431127` (build property `DASHURI_PLAY_CLOUD_PROJECT_NUMBER`) |

Checked inside the bundle: production backend, Supabase and Firebase values present; no dev project, dev backend, dev Supabase, test phone number, test Razorpay key or UI-preview switch; cleartext traffic off; signed with the upload key (SHA-1 `6D:D5:F4:88:D1:11:7B:6F:4D:B4:2B:4A:48:31:B8:F7:DB:56:47:56`).

## Authentication readiness (Firebase `dashuri-prod`)

| Check | Result |
|---|---|
| Phone sign-in enabled, SMS region India only | Pass |
| Android app registered (`com.bkenterprises.dashuri`) | Pass |
| Upload-key SHA-1 and SHA-256 registered | Pass |
| A second SHA-1 (`E2:AF:CD:A3:BB:20:49:5B:C9:0D:B3:8F:09:A1:06:56:9B:69:63:21`) and SHA-256 (`76:80:E5:0B:48:D6:5A:45:44:F1:B3:D1:8B:CE:B1:4B:59:AA:9D:4E:64:01:A6:A5:5B:A0:4D:3E:1F:73:F0:CA`) registered | **You confirm** these are the Play App Signing certificate (step A) |
| Play Integrity API enabled in `dashuri-prod` | **Was off; enabled 2 Dec.** Without it Firebase falls back to reCAPTCHA even for Play builds |
| API key restricted to the app and its fingerprints; allows Identity Toolkit, Secure Token, Installations, FCM registrations | Pass (not weakened) |
| Test phone numbers / unlimited OTP numbers in production | None (correct) |
| Per-number OTP limit | 3 per day (backend). Real numbers only; resends count |
| Firebase SMS daily spend cap | **Not set** (no quota in the project config). Set one in the Firebase console |

## Steps for you in Play Console

**A. Confirm the signing fingerprints.** Play Console → the app → Test and release → App integrity → App signing → "App signing key certificate". Its SHA-1 must be `E2:AF:CD:A3:BB:20:49:5B:C9:0D:B3:8F:09:A1:06:56:9B:69:63:21` and its SHA-256 `76:80:E5:0B:48:D6:5A:45:44:F1:B3:D1:8B:CE:B1:4B:59:AA:9D:4E:64:01:A6:A5:5B:A0:4D:3E:1F:73:F0:CA` (the values registered in Firebase). If it differs, add the Play value (SHA-1 and SHA-256) in Firebase. This is the step that makes sign-in work on Play-installed builds.

**B. Link Play Integrity (optional, for the Free Call Card only).** Play Console → App integrity → Integrity API → link Cloud project `dashuri-prod` (72063431127). Phone sign-in does not need this.

**C. In-app products.** Monetize → Products → In-app products: create and **activate** `diamonds_4000`, `diamonds_12500`, `diamonds_26000`, `diamonds_54000`, `diamonds_140000`, `diamonds_290000` with the prices in the app (₹99, ₹299, ₹599, ₹1,199, ₹2,999, ₹5,999). Add your Google accounts as **license testers** (Setup → License testing) so purchases are free test purchases.

**D. Upload the bundle.** Test and release → Testing → **Internal testing** → Create new release → Upload `dashuri-production-0.1.0+11.aab` → release name "0.1.0 (11) production QA" → release notes → Next → Save → **Review release** → **Start rollout to Internal testing**. Internal testing does not need review; it is private.

**E. Testers.** Internal testing → Testers tab → Create email list "Dashuri QA" → add the Google accounts used on the two phones → Save. Max 100 testers.

**F. Opt-in link.** Same tab → "How testers join" → copy the **web link**. On each phone, signed in with a tester account, open the link → "Become a tester" → "Download it on Google Play" → install. (It can take a few minutes after rollout. Install only from this link.)

**G. First sign-in.** Use two real numbers you can receive SMS on. Each gets at most 3 codes a day.

## Needs your approval before the test

1. ~~Deploy the two backend bug fixes~~ **Done 2 Dec 2026**: revision `dashuri-api-00004-8z2` (image `prod-3dd229b`). Verified on production: a blocked word returns `community_guidelines`, a phone number still returns `contact_details`, and a suspended account's `/v1/me` reports `suspended`.
2. ~~Erase the earlier API test data~~ **Done 2 Dec 2026**: the five test accounts and all their calls, chats, ledger entries, strikes and reports were deleted, and production's table counts match the pre-test snapshot (reference data only).

## What the QA covers, and what to expect

- Registration, login, real SMS, session persistence and logout: works through Firebase with Play Integrity.
- A new host needs approval: sign up, apply as a host, start verification, then staff approve (admin console or API). Tell me when the host account exists and I will approve it.
- Diamonds for call tests: buy through Play test purchase, or staff credit with two admins (dual control).
- First free call (Android only), then paid calls; billing is per connected second.
- Moderation runs for the first 180 s of each call (Stream); chat filter is on; five strikes suspend.
- Off in production by design: gifts, arrival photos, in-call chat, Reels, Razorpay, payouts.
- After testing: erase the test accounts again.
