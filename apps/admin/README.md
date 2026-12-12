# Dashuri Admin (staff web console)

A small React + Vite web app for staff. It replaces running SQL by hand to:

- review **Verified Host** badge requests (face video + live photo; approve, reject, request info, suspend, reinstate, revoke). Hosting itself is open: anyone 18+ can host without approval, unverified hosts get 5 connected calls, and only Verified Hosts can withdraw. The call price is set by level (600/900/1,200/1,800/2,400 Diamonds/min);
- see each person's **age** (self-declared date of birth) and **gender** (locked after sign-up) on host, report and strike pages;
- review **reels**, **arrival photos** and strikes (5 active strikes suspend an account);
- review **profile photos**;
- decide **reports**, **automated nudity flags** and **appeals**;
- see the **books** (Google Play Billing only; Razorpay is dormant and kept for refunds and reconciliation of older orders), approve **withdrawals** (manual UPI/bank payout, 5% fee) and run **two-person ledger adjustments**.

It has no business logic of its own. Every action calls an existing backend endpoint, and the backend checks the staff role, writes the audit log and enforces every rule again. Hiding a button in the console never grants or removes a permission.

## Who can sign in (Dashuri Admin, 8 Dec 2026)

Admin accounts are **strictly separate from Dashuri app accounts**:

- Staff sign in with **email + password + a 6-digit code from an authenticator app** (Google Authenticator or similar). There is no phone sign-in.
- The API gives them its own session token (12 hours). It is accepted only on `/v1/admin/*`; app (Supabase) tokens are refused there, and staff tokens are refused everywhere else (`backend/internal/modules/staff`, `staff.Gate`).
- Staff live in the `staff` schema (`supabase/migrations/20261208000100_staff_accounts.sql`). Each has an `auth.users` row only because the "decided_by" columns reference `identity.accounts`; that row has no phone, no email, no identity and is banned forever, so Supabase never issues it a session.
- 5 wrong passwords or codes lock the account for 15 minutes. A code works once.

| Role | Can do |
|---|---|
| **Owner** (one) | Everything, plus the **Admins** page: add an admin, disable/enable, reset (new setup link), remove. Nobody can change the owner. |
| **Admin** | Everything except the Admins page. |

The backend still enforces every rule (roles, two-person ledger approvals). Staff accounts are not app accounts, so reviewing a host or reel that belongs to the owner's own Dashuri account is allowed (founder, 8 Dec 2026).

### Adding an admin
Owner → **Admins** → name + email → **Add and get setup link**. Send the link yourself (WhatsApp etc.). It works once for 72 hours: the admin scans a QR code into their authenticator app, chooses a password (12+ characters) and enters a code. Lost phone or password: the owner presses **Reset** and sends the new link.

### The owner's own first link (or recovery)
Nobody can reset the owner in the app. Run, in your own terminal:

```sh
scripts/staff-owner-invite.sh                 # prints the link; writes only its hash to ~/Desktop/play-support/staff-owner-setup.hash
```

Then create the owner row with that hash (SQL editor or migration tooling):

```sql
select staff.create_member('ifbkelse@gmail.com', 'Balakumaaran', 'owner', '<hash>', now() + interval '72 hours', null);
-- recovery instead: update staff.members set status = 'invited', password_hash = null, totp_secret = null,
--   setup_token_hash = '<hash>', setup_expires_at = now() + interval '72 hours' where role = 'owner';
-- and: update staff.sessions set revoked_at = now() where revoked_at is null and member_id = (select id from staff.members where role = 'owner');
```

### Server settings
- `ADMIN_ORIGINS=https://dashuri-admin.web.app` (CORS).
- Authenticator secrets are sealed with AES-GCM using `STAFF_SECRET_KEY` (base64 of 32 bytes), or, when unset, an HKDF subkey of `PAYOUT_DATA_KEY`. Neither set: sign-in answers 503 `staff_not_configured`.

## Install as an app

The console is an installable web app (`public/manifest.webmanifest`, `public/sw.js`, its own dark "ADMIN" icon so it is never confused with the Dashuri app):

- **Android (Chrome):** open https://dashuri-admin.web.app → ⋮ → **Install app** (or **Add to Home screen**).
- **Mac (Chrome or Edge):** open the site → the install icon in the address bar, or ⋮ → **Cast, save and share → Install page as app**. It opens in its own window and appears in Launchpad / the Dock.
- **Mac (Safari 17+):** File → **Add to Dock**.

The service worker caches nothing, so data is always live and no review media stays on the device.

## Media

Photos, live photos, face videos and reels open **inside the app** (`src/components/MediaViewer.tsx`): photos zoom (wheel, pinch, double-tap, ± buttons) and pan; galleries move with the arrows; videos play with sound, seek, full screen and 0.5×–2× speed. Review video links last 15 minutes; the Reels page fetches fresh links when the queue is older than 12 minutes (the old console played expired links, which is why reels would not play).

## Run locally

```sh
cd apps/admin
npm install
cp .env.example .env.local      # VITE_API_BASE_URL only
npm run dev                     # http://localhost:5173
```

`npm test` runs the unit and screen tests. `npm run build` type-checks and builds `dist/`.

## Deploy (Firebase Hosting, free tier)

**Live since 7 Dec 2026:** https://dashuri-admin.web.app (Firebase Hosting site `dashuri-admin` in project `dashuri-prod`), talking to the production API. The API allows it through CORS (`ADMIN_ORIGINS=https://dashuri-admin.web.app`, revision dashuri-api-00010-cj8).

Sign-in is email + password + authenticator (see above).

To redeploy:

```sh
VITE_API_BASE_URL=https://dashuri-api-72063431127.asia-south1.run.app \
npx vite build --mode production
firebase deploy --only hosting:dashuri-admin --project dashuri-prod   # needs a Firebase CLI login with access to dashuri-prod
```

All of these values are public (they ship in the page). A process environment variable overrides `.env.local`, so a local `.env.local` never leaks into a production build; check `dist/` has no `localhost` or `sb_secret` before deploying.

## Security notes

- The browser holds only the API address and the staff member's own session token (12 hours, revoked on sign-out). No key of any kind is in the bundle.
- Private verification evidence opens through a link that expires after 5 minutes. Each open is audited before the link is issued.
- Viewing the photo queue, a verification file and the books is audited by the backend. So the console never reads those in the background: counts are fetched on page load and after decisions, never polled.
- Pages are `noindex`. The session is stored in this browser under its own key, and Sign out clears it.

## Backend endpoints added for the console (2026-11-24)

All read-only and staff-only (OpenAPI: `api/openapi/dashuri.v1.yaml`):

| Endpoint | Roles | What |
|---|---|---|
| `GET /v1/admin/me` | moderator, admin, finance | Your name and roles |
| `GET /v1/admin/users?ids=` | moderator, admin, finance | Display names for up to 50 ids |
| `GET /v1/admin/host-applications` | moderator, admin | Legacy host activations (the tab shows only if any exist) |
| `GET /v1/admin/profiles/{userId}` | moderator, admin | Staff view of a profile: any account status, plus `account_status`, `date_of_birth`, `age`, `age_method`, `gender` |
| `GET /v1/admin/appeals` | moderator, admin | Appeals with the original action |
| `GET /v1/admin/ledger/adjustments` | finance, admin | Adjustment proposals (`proposed_by_me`) |
| `GET /v1/admin/audit` | admin | Recent audit events (only the reason is exposed) |

The moderation queue also gained `details` (the reporter's own text). CORS for listed origins is in `backend/internal/platform/httpx/cors.go`.

## Known limits

- Age is self-declared at sign-up; no ID vendor is connected. The console warns when a declared age is under 18.
- Queues are not polled: press Reload or revisit the page to see new items.
- Lists show up to 100 items (no paging yet), which is enough for now.
