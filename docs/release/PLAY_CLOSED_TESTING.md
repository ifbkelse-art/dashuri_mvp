# Play Closed Testing: Dashuri 0.1.0 (13), production v1

Prepared 2 Dec 2026. This is the first **Closed testing** release of the production app on Google Play. Internal testing (build 0.1.0+11) was the private QA step; this release starts the 12-testers-for-14-days clock a personal Play account needs before it can apply for production access.

**Status of this document:** everything I could do from the codebase and hosted projects is done and recorded here. The Play Console steps below can only be done by you, signed in as the account owner. Nothing here has been uploaded.

## 1. The build

| Item | Value |
|---|---|
| Artifact | `apps/mobile/build/app/outputs/bundle/release/dashuri-production-0.1.0+13.aab` |
| SHA-256 | `22ba34bea4e717fc9b0e75ad64a7a3ecc44478f6a6fbd75d4bfa5fe351194fd8` |
| Size | 93,666,440 bytes (93.7 MB) |
| Version | 0.1.0, version code **13** (higher than every earlier build, so it can be uploaded even if build 12 was) |
| Built from | commit `5176e32` (`main`), `lib/main_production.dart`, `config/production.json`; Play Integrity project number `72063431127` |
| Signing | Upload key (alias `upload`); Play App Signing re-signs it. SHA-1 of the upload key `6D:D5:F4:88:D1:11:7B:6F:4D:B4:2B:4A:48:31:B8:F7:DB:56:47:56` |
| Backend | `dashuri-api-72063431127.asia-south1.run.app`, revision `dashuri-api-00005-hrn` (image `prod-546ca05`), 100 % traffic, `/readyz` 200. **No backend change is needed for this build** (nothing under `backend/` or `supabase/` changed after it) |
| Supabase / Firebase | `dashuri-prod` (`qrexseposyzqzjpyxslv`); Firebase project `dashuri-prod`, app id `1:72063431127:android:80522e4e7eb7837f6d5b92` |

### What changed since the Internal-testing build (+11)
- Call summary waits for the final bill before showing (`9f3211a`).
- Sign-in step timing and clearer failures (`9f3211a`).
- Discover no longer throws when the page is closed while hosts are loading (`10097f8`).
- **In-app legal pages now match the website's policy version 1.1** (effective 1 Dec 2026): the "Draft — placeholders, not legally binding" banners are gone, the Grievance Officer entry names the officer and contacts, and the host agreement shows version 1.1. The website remains the full, governing text.

## 2. Production backend settings (read from Cloud Run on 2 Dec; no secrets shown)

| Setting | Value | Meaning for the test |
|---|---|---|
| `DASHURI_ENV` | production | Test shortcuts refused |
| `OTP_DAILY_LIMIT_PER_NUMBER` | 3 | Each real number gets at most 3 codes a day (resends count) |
| Unlimited-OTP numbers / Firebase test numbers | none | Real SMS only |
| `MODERATION_ENABLED` / provider | true / Stream | Call frames checked in the first 180 s; chat word filter on; 5 strikes suspend |
| `FREE_CALL_ENABLED` | true (build 13). Removed from build 14 and the next API | The Free Call Card was removed on 3 Dec 2026 |
| `RAZORPAY_ENABLED`, `CASHFREE_ENABLED`, `PLAY_ALT_BILLING_ENABLED` | false | **Diamonds are bought through Google Play only** |
| `PAYOUTS_ENABLED` | false | Host withdrawals are not open |
| `GIFTS_ENABLED`, `ARRIVAL_PHOTOS_ENABLED`, `CHAT_MESSAGE_CONTEXT_ENABLED` (in-call chat), `REELS_ENABLED` | false | Not part of v1 |
| `ARRIVAL_PHOTO_AUTO_APPROVE_UNSCANNED` | false | Correct for production |

## 3. Checks I ran

| Check | Type | Result |
|---|---|---|
| `scripts/validate.sh` on the release commit: Dart format, static analysis, dependency rules, all Flutter tests, Go format / vet / `-race` tests / build, migration checks | Automated | **pass**: format, analysis, dependency rules, all Flutter tests, Go vet / `-race` tests / build, and all migration invariants. (The migration step needs a UTF-8 locale: run it as `LANG=en_US.UTF-8 LC_ALL=en_US.UTF-8 scripts/validate.sh`.) |
| Settings, Host and Discovery package tests after the legal-text change | Automated | pass (part of the run above) |
| Auth E2E on an Android **emulator** against **dev** (login, restart, refresh, logout, suspended, unsuspended) | Emulator | pass today (see GO_AUTH_PROPOSAL §12, §14.10–14.11) |
| Bundle inspection: production URLs only; no dev/test values; cleartext off; signature verifies | Automated | **pass**: `jarsigner` verifies and the signer is the upload key; merged manifest has versionCode 13, versionName 0.1.0, cleartext traffic off, no foreground-service permissions; the bundle holds the production backend, Supabase and Firebase values and none of the dev project ids, dev backend, test phone number, test Razorpay key or UI-preview switch |

**Not verified (be clear before you rely on them):**
- Real SMS delivery and Play Integrity on a Play-installed build (needs your two phones).
- Play Billing purchases, refunds and the RTDN path on production (needs the in-app products to exist and a licence tester).
- The Internal-testing retests listed in `docs/release/PLAY_INTERNAL_TESTING.md` for builds +11 to +13 (host Wi-Fi off about 30 s, host app in background about 20 s, customer in background): they need real phones.
- Anything about how Google's review will treat the app (see section 6).

## 4. Steps for you in Play Console (about 1–2 hours)

**A. Confirm the app-signing fingerprints.** Test and release → App integrity → App signing → "App signing key certificate". SHA-1 must be `E2:AF:CD:A3:BB:20:49:5B:C9:0D:B3:8F:09:A1:06:56:9B:69:63:21`, SHA-256 `76:80:E5:0B:48:D6:5A:45:44:F1:B3:D1:8B:CE:B1:4B:59:AA:9D:4E:64:01:A6:A5:5B:A0:4D:3E:1F:73:F0:CA` (what Firebase `dashuri-prod` has). If it differs, send me the values and I'll register them; sign-in fails on Play installs until then.

**B. App content (Policy → App content). All must be complete before a closed release can be sent to review.**

| Declaration | What to enter |
|---|---|
| Privacy policy | `https://dashuri.netlify.app/privacy/` |
| App access | "All or some functionality is restricted": sign-in needs a mobile number and an SMS code. Provide a **reviewer account** (decision 1 in section 6) |
| Ads | No ads |
| Content rating | Complete the questionnaire honestly: user-to-user video chat and messaging, user-generated content, purchases. Expect a mature-audience rating |
| Target audience | **18+ only** |
| Data safety | See section 5 |
| Account deletion | `https://dashuri.netlify.app/delete-account/` (also available in-app: Settings → Delete account) |
| Child safety standards | `https://dashuri.netlify.app/child-safety/` |
| Financial features / government / health / news | Declare what applies; none of the app's features are loans, crypto or banking |

**C. Store listing (Grow → Store presence → Main store listing).** Assets are ready in `docs/play-store/` (icon 512, feature graphic 1024x500, four 1080x1920 screenshots). Draft text (check it, change anything; it must not promise anything the app doesn't do):

- **App name:** Dashuri
- **Short description (80 max):** Face-to-face video conversations with verified hosts across India.
- **Full description:**
  > Dashuri connects adults in India for real, face-to-face video conversations with hosts who speak your language.
  >
  > • Browse hosts by language and availability
  > • Talk on live video, billed per minute at the rate shown before the call
  > • Chat with hosts you have spoken to
  > • Buy Diamonds securely through Google Play
  > • Report or block anyone at any time
  >
  > Safety first: Dashuri is for adults aged 18 and over. Every account uses a verified mobile number, and hosts are verified before they can take calls. Calls are checked automatically for nudity during the first minutes, and accounts that break our Community Guidelines are suspended.
  >
  > Dashuri is operated by BK Enterprises. Help: contact.dashuri@gmail.com
- Keep prices and the words "dating", "companion" and "earn money" out of the listing (Play policy risk, see section 6).
- Contact email `contact.dashuri@gmail.com`, website `https://dashuri.netlify.app`.

**D. In-app products (Monetize → Products → In-app products).** Create and **activate** `diamonds_4000`, `diamonds_12500`, `diamonds_26000`, `diamonds_54000`, `diamonds_140000`, `diamonds_290000` at ₹99, ₹299, ₹599, ₹1,199, ₹2,999, ₹5,999. Add your tester Google accounts under Setup → License testing so purchases are free test purchases. **The product ids and prices must match exactly what is in the app and database.**

**E. Create the Closed testing release.** Test and release → Testing → **Closed testing** → create a track (or use the default) → Countries/regions: **India** → Testers: create an email list (Google accounts) or a Google Group → Create new release → upload `dashuri-production-0.1.0+13.aab` → release name `0.1.0 (13)` → paste the release notes below → Save → **Send for review**. Closed testing is reviewed by Google, usually within a few days for a first release.

**F. Testers.** You need **at least 12 testers who opt in and stay opted in for 14 continuous days** before a personal account can apply for production access. Add 15–20 to leave margin. Each tester: open the opt-in link, "Become a tester", install from Play. Their sign-in uses real SMS (3 codes a day per number).

**G. Firebase SMS spend cap.** Firebase console → project `dashuri-prod` → Authentication → Settings → SMS (usage/quota) → set a daily or monthly SMS cap. It is not set today, and 20 testers sign in by SMS.

### Release notes (500 characters max)
> First closed-test release of Dashuri. Sign in with your mobile number, browse hosts, chat, and make video calls billed per minute. Buy Diamonds through Google Play (test purchases are free for licensed testers). Please report anything that breaks from Help & support. Not available yet: host withdrawals, gifts, Reels and in-call chat. Your first call is free.

## 5. Data safety form: what the app does (you confirm each answer)

| Data | Collected | Shared | Why | Optional |
|---|---|---|---|---|
| Phone number | Yes | With service providers (Firebase Auth sends the SMS) | Account, sign-in | No |
| Name, photo, optional city | Yes | Other users see name, photo, city | Profile | City is optional |
| Date of birth | Yes | No | 18+ check | No |
| Approximate location | Used once to find the nearest city; coordinates not stored | No | Nearest city | Yes ("Use my location") |
| Messages | Yes | Other participant | Chat | No |
| Video/audio in calls | Streamed through Stream (service provider); not recorded; still frames checked for nudity in the first minutes; frames linked to a report are kept | Stream | Calls, safety | No |
| Purchase history | Yes | Google Play | Diamonds | No |
| Device or other IDs | Push token, hashed device identifier, Play Integrity result, app version | Firebase / Google | Notifications, fraud prevention | No |

Also: data is encrypted in transit; users can request deletion (in-app and web link above). Check `READ_EXTERNAL_STORAGE` (photo picker) against the form. This table follows the website's Privacy Policy v1.1; if the two ever disagree, fix both together.

## 6. Decisions only you can make

1. **Reviewer account for Google's review: DONE (2 Dec, founder-approved).** One Firebase test phone number, `+919999900099`, was added to `dashuri-prod` with a generated fixed code. The code is **not** in this repo or in chat: read it from `~/.dashuri/reviewer-login.txt` on your Mac (`cat ~/.dashuri/reviewer-login.txt`) and paste it into Play Console → App content → App access. The reviewer creates the account on first sign-in and goes through onboarding (18+ date of birth, profile). The backend still allows 3 code requests per number per day. **Not tested end to end** (a real sign-in would create a production account). **After Google approves the release, tell me and I'll remove the number** (it is the only test number on production, and it is a standing sign-in for anyone who knows the code).
2. **Prices are final: DONE (2 Dec, founder-approved).** All six packages on production are now `provisional = false` with unchanged prices (₹99, ₹299, ₹599, ₹1,199, ₹2,999, ₹5,999), so Buy Diamonds no longer shows the "provisional" notice. The Play in-app products (step D) must use exactly these prices.
3. **Policy risk.** Paid one-to-one video with hosts can be read against Play's sexual-content and "compensated" policies. Keep the listing and screenshots plain and professional (the draft above does). Expect a possible rejection or questions in review. If it happens, send me the message and we respond with the safety controls (18+ gate, ID-verified hosts, moderation, reporting, strikes).
4. **Legal review.** The policies were written without a lawyer or CA (founder decision, 25 Nov). They are published and the app now shows them as v1.1 summaries. A lawyer's review (#38) remains recommended before you promote beyond closed testing.

## 7. Known limits in this release (for you and testers)
- Host withdrawals are off (host earnings accrue; payouts open later).
- Gifts, arrival photos, in-call chat and Reels are off.
- Push notifications cover chat only; incoming calls need the app open (calls are not kept alive in the background).
- Admin console is not deployed yet: host approvals and moderation decisions are done by me through the API on request. Say if you want it deployed before the test (a production deploy, so your approval).
- No point-in-time database recovery on the free Supabase plan (item #9): back up before inviting many testers if you want one.
- No automatic error alerts yet (item #8).

## 8. Rollback
- **App:** Play Console → Closed testing → halt the rollout (testers keep what they installed); upload a fixed build with a higher version code. Build 0.1.0+11 remains the last Internal-testing build.
- **Backend:** no backend change is part of this release, so there is nothing to roll back. (Revision `00005-hrn` added the call-presence check-ins that builds 11 and later call; routing back to `00004-8z2` would remove them, so fix forward instead.)
- **Flags:** any feature misbehaving is switched off by a server flag, without an app release.
