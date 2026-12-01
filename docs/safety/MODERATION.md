# Moderation: chat filter, AI checks, strikes and suspension

Production moderation spec, implemented 1 Dec 2026. The backend is authoritative for everything below; the app only shows the outcome.

## Overview

| Content | How it is checked | On a violation |
|---|---|---|
| In-app chat and in-call chat | **Deterministic dictionary** (no AI, no network call) | Message refused before delivery + incident (strike) |
| Contact details in chat (phone, UPI, email, links) | Existing `textfilter.ContainsContactDetails` | Message refused; **no strike** (unchanged) |
| Host arrival photos | **AI** (`MODERATION_PROVIDER`: Stream or Sightengine) | Rejected + incident (strike); uncertain or failed scans wait for staff |
| Video calls, first 180 s after connect | **AI** on frames sent every 20 s by each participant's own camera | Call ended (`moderation_violation`) + incident (strike) |
| Everything after 180 s | User reports, as before | Staff decision |

All of it lives in the existing `moderation` module (`backend/internal/modules/moderation`). There is no parallel system:
- `strikes.go`: incidents, strikes, suspension, admin operations.
- `strikes_http.go`: admin routes.
- `service.go`: video frames.

Supporting pieces:
- Dictionary matcher: `textfilter/prohibited.go`, a pure library.
- Chat hook: `chat/service.go` `screen`.
- Arrival hook: `hosts/arrival.go`.
- Wiring: `app/text_screen.go`, `wire_moderation.go`, `wire_hosts.go`, `wire_chat.go`.

## 1. Chat dictionary

**Dictionary.** It lives in `moderation.blocked_terms`, starting from the seed in migration `20261204000200`. Admins edit it under **Moderation & strikes → Word list**. It is server-only: clients and API responses never contain it, and the audit log records only the term id and category. The cache refreshes every 60 s, and immediately on the instance that made an edit.

**Normalization.** Text is prepared in this order before matching:
1. Unicode NFKD, with accents and zero-width characters removed, and fullwidth characters folded.
2. Lowercase.
3. Look-alike Cyrillic and Greek letters mapped to Latin letters.
4. Leetspeak mapped to letters (`0→o 1→i 3→e 4→a 5→s 7→t @→a $→s !→i …`).
5. Repeated letters collapsed (`fuuuck → fuck`).
6. Text split into words, and runs of single letters joined (`f u c k`, `f.u.c.k → fuck`).

**Match kinds:**

| Kind | Matches | Use for |
|---|---|---|
| `word` | A whole word, plus `s / es / ing / er / ed / y` | Most terms. "class", "Scunthorpe" and "Dickens" are not flagged. |
| `phrase` | Consecutive words | "send nudes" |
| `strong` | Also a term split across words (`fu ck`), at the start of a word (`fuckface`), or across the sender's last 4 messages in 2 minutes (`fu` → `ck`) | Distinctive terms only. A match must start and end on word boundaries, so a term inside another word never matches. |

**When a message is refused:**
- The server returns **409** `business_rule` with `rule: message_rejected` and `errors: [{field: body, reason: community_guidelines}]`.
- The app shows a neutral notice ("This message wasn't sent. It goes against Dashuri's chat guidelines…") and keeps the draft.
- Older app builds show their existing filter notice.
- Nothing is stored in `chat.messages`, and nothing is pushed or broadcast.
- The incident never contains the message text.

**One incident per message.** The incident's dedupe key is the client's message id. Without one, it is a hash of the body per minute, so retries count once.

**Known limits:**
- Spelling variants (`fvck`, `phuck`) need their own entries.
- A word split across messages is caught only for `strong` terms.
- Words already delivered stay delivered; only the completing message is refused.

## 2. Host arrival photos

Order of checks in `ConfirmArrivalPhoto`:
1. **Validate and re-encode** the image. This strips metadata. The re-encoded JPEG gets a **SHA-256 fingerprint** (`content_sha256`).
2. **Repeat of a rejected image** (same pixels, any metadata, any host): rejected with `content_policy_repeat` **without a scan**, plus an incident.
3. **AI scan** with the explicit score from the provider:
   - **≥ 0.6:** rejected, plus an incident.
   - **0.3–0.6 (uncertain):** `pending_review`; staff decide.
   - **< 0.3:** approved.
   - **Provider error or timeout:** `pending_review` (fail closed).
4. **Without a scanner:** `pending_review`. `ARRIVAL_PHOTO_AUTO_APPROVE_UNSCANNED` is refused in production by config validation.

When staff reject a photo, the same incident is recorded. The dedupe key `arrival:<photoId>` means a classifier rejection and a staff rejection of one photo count once.

## 3. Video calls: first 180 seconds

**The window is set by the server.** `moderation_window_ends_at` is the moment the video provider reports both participants live, plus 180 s. It is set once, on the Connecting→Active change, and never reset by a pause, reconnect, app restart or rejoin. Frames outside the window are refused (`moderation_window_closed`).

**Frames:**
- Each participant's app sends a frame from its **own** camera every 20 s, so the sender is the violator.
- Frames are rate-limited to one per 8 s per person.

**On a frame at or above 0.6 (explicit):**
1. Open an automated report with the frame-check evidence reference (existing behaviour).
2. **End the call** with end reason `moderation_violation` (staff enforcement keeps `moderation`). This stops the provider call for both users and publishes `call.moderation_ended`. A terminal call is left unchanged, so this is idempotent.
3. **Settle** with the existing rules: only the connected, billable seconds from the provider's timeline. There is one ledger entry per call (unique idempotency key) and one reservation release. **Founder decision (1 Dec 2026): keep this rule even when the host is the violator.** The customer pays for the connected time received; there is no waiver.
4. **Record one incident** per call and violator (`video:<callId>:<userId>`) with provider and confidence.

**Fail-safe policy if the provider is down:**
- The frame is answered `503 moderation_unavailable`, and the app sends the next one.
- If no frame for a participant is checked for 60 s inside the window, the `moderation-missing-frames` job queues a staff review for that call (`CheckMissingFrames`).
- Calls are **not** ended because the provider is down.
- Customers are only ever charged for connected time.

## 4. Strikes and suspension

- **`moderation.events`:** one row per incident. `dedupe_key` is unique. Rows can't be deleted, and nothing can be updated except the one-time reversal (enforced by a trigger).
- **`moderation.user_strikes`:** active strikes and total events per user.
- **`moderation.policy`:**
  - `suspend_threshold`, default **5**.
  - Per-source switches: `chat_strikes`, `photo_strikes`, `video_strikes`.
  - Editable by admins, and audited.

**Recording an incident.** It is one transaction:
1. Lock the user's strike row.
2. If the dedupe key exists, change nothing.
3. Otherwise insert the event and count a strike if the policy says so.
4. At the threshold:
   - set `identity.accounts.status = 'suspended'`;
   - insert `safety.enforcement_actions` (`suspend`, reason "automatic: N moderation strikes");
   - take the host offline;
   - write `audit.events` (`moderation.auto_suspended`).
5. After commit, the user's **live calls are ended**.

Admin accounts are never auto-suspended; their incidents are still recorded. This keeps the operator from being locked out.

**What suspension means.** It uses the existing account state, checked on **every request** by the auth middleware. A suspended account can only:
- `GET /v1/me`
- `GET /v1/me/enforcement`
- `POST /v1/appeals`

Everything else returns 403. That covers calls (starting or accepting), chat, arrival photos, purchases and wallet use. Reconnecting doesn't help, because the database is checked each time. Existing JWTs stay valid for those three routes only. The app's existing account-status screen shows the suspension and the appeal form.

**Admin controls.** Under **Moderation & strikes** in the console:

| Who | Can |
|---|---|
| Moderators and admins | List events (filter by source), see flagged and suspended users, open a user (strikes, events, suspension reason), reverse a strike (with a reason, never their own) |
| Admins only | Unsuspend (reason required), edit the word list, change the policy |

Reversal lowers the strike count; it doesn't lift a suspension on its own. Every action is audited (`moderation.event_reversed`, `moderation.unsuspended`, `moderation.policy_updated`, `moderation.term_added`, `moderation.term_enabled`). Appeals of a report-based enforcement keep the existing appeal flow.

## API (staff)

| Method | Path | Role |
|---|---|---|
| GET | `/v1/admin/moderation/events?user_id=&source=&before=` | moderator, admin |
| GET | `/v1/admin/moderation/users[?suspended=true]` | moderator, admin |
| GET | `/v1/admin/moderation/users/{userId}` | moderator, admin |
| POST | `/v1/admin/moderation/events/{eventId}/reverse` `{reason}` | moderator, admin (Idempotency-Key) |
| POST | `/v1/admin/moderation/users/{userId}/unsuspend` `{reason}` | admin (Idempotency-Key) |
| GET / PUT | `/v1/admin/moderation/policy` | read: moderator, admin; write: admin |
| GET / POST | `/v1/admin/moderation/terms` | admin |
| POST | `/v1/admin/moderation/terms/{termId}/enabled` `{enabled}` | admin |

## Configuration

| Env | Production |
|---|---|
| `MODERATION_ENABLED` | `true` |
| `MODERATION_PROVIDER` | `stream` (uses `STREAM_API_KEY` / `STREAM_API_SECRET`) |
| `STREAM_MODERATION_CONFIG` | `dashuri_call_frames` (Stream policy: AI image, sync, Explicit + non-explicit nudity rules, action *flag*) |
| `ARRIVAL_PHOTO_AUTO_APPROVE_UNSCANNED` | `false` (enforced) |

**Migrations:**
- `20261204000100_moderation_strikes.sql`: tables, trigger, `content_sha256`, RLS and grants.
- `20261204000200_moderation_terms_seed.sql`: starter word list.

The dictionary and policy need no environment variables.

## Logging

Structured `slog` lines:
- `moderation incident` (source, category, user, event, strike, suspended);
- `chat message rejected by prohibited-term check` (source, category, split; never the text);
- `arrival photo scan failed; queued for review`;
- `nudity classifier` errors;
- `job failed` for the missing-frames job.

Failures are also stored in `platform.job_runs`.
