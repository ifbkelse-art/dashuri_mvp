# #28 — Which features ship on at launch

## DECIDED 7 Dec 2026 (founder)

- **In-call chat: ON.** **Arrival photos: ON.** **Virtual gifts: ON** (founder chose this against the recommendation below, accepting the B-G5 chargeback gap and the B-G6 Play review risk).
- **Gift rules: as built, "like usual stranger-chat apps": anyone can send any gift their Diamonds cover.** Promotional Diamonds are giftable (spent first, risk-flagged `promotional_diamonds`); limits stay at 6 gifts per call per minute and 1,000,000 Diamonds per 24 h, which is above the most expensive gift (Castle, 300,000) so it never stops a single affordable gift. No new-account cap.
- **Staff (#34): only the founder for now** (admin; covers moderation and finance).
- Done: production API revision `dashuri-api-00011-g7n` with `CHAT_MESSAGE_CONTEXT_ENABLED`, `ARRIVAL_PHOTOS_ENABLED` and `GIFTS_ENABLED` = true; app build 0.1.0+20 with the three `DASHURI_*_ENABLED` flags.
- Still open, tracked elsewhere: chargeback Bean clawback (#15), Play policy wording for gifts (#40).

The text below is the analysis as prepared before the decision.

Prepared 7 Dec 2026 for the founder. Nothing below has been switched on: every feature is still **off** in production (backend flags on Cloud Run `dashuri-api`, app flags absent from `apps/mobile/config/production.json`, which means off). Each one needs only a flag change, because all the database tables are already in the production database.

## Summary and recommendation

| Feature | Recommendation | Why | What turning it on takes |
|---|---|---|---|
| **In-call chat** (text during a video call, joins the normal chat afterwards) | **On at launch** | No money involved; the chat word filter and 5-strike system already cover it; it ran on dev since 23 Nov | Backend `CHAT_MESSAGE_CONTEXT_ENABLED=true` (new revision), then app `DASHURI_IN_CALL_CHAT_ENABLED=true` in the next build |
| **Arrival photos** (host takes a live selfie when going online; customers see it) | **On at launch, after #34** (staff roles granted) | Builds trust (the customer sees how the host looks today). Photos are scanned by the same Stream check as calls (already on, free tier); a scan error waits for staff, so someone must hold the moderator role | Grant moderator role (#34) → backend `ARRIVAL_PHOTOS_ENABLED=true` → app `DASHURI_ARRIVAL_PHOTOS_ENABLED=true` in the next build |
| **Virtual gifts** (customer sends a paid gift during a call; host earns Beans) | **Off at launch; turn on in an update** | Two P0 gaps: no Bean clawback when a purchase is charged back (#15 / B-G5), and Google Play review risk for paid gifts that become creator earnings (B-G6), which matters most during the first review of a dating-adjacent app | Close #15, review Play policy, decide the sub-questions below, then backend `GIFTS_ENABLED=true` + app `DASHURI_GIFTS_ENABLED=true` |
| **Reels** | **Off** (unchanged) | Waits on Cloudflare R2 (#26) | — |

Order for any feature: database (already done) → backend flag → app flag in a new build. Turning a backend flag off again takes one new Cloud Run revision (about a minute) and loses no data.

## In-call chat — details

- One conversation per call: during the call the panel shows only that call's messages; after the call they appear in the normal Chat with that person. Never copied.
- Panel is see-through (no background), at most 38% of the screen, selfie camera only (founder decisions 22–23 Nov).
- Moderation: the chat word filter (84 terms, threshold 5) and strikes apply to in-call messages too.
- Responsiveness audit: `docs/chat/RESPONSIVENESS_AUDIT.md`. Not yet tested on a physical phone with the production build — part of #31.

**Decision needed:** on at launch? (recommended: yes)

## Arrival photos — details

- In-app front camera only (never the gallery, no filters), 720p.
- Moderation in production: Stream image check (`MODERATION_ENABLED=true`, provider Stream). Explicit → rejected and a strike; scan error → staff review in the console (*Arrival photos*). Auto-approving unscanned photos is refused by the server in production.
- Retention: deleted 24 h after the session ends or the photo is removed, 7 days after a rejection.

**Decisions needed:**
1. On at launch? (recommended: yes, once a moderator exists)
2. Keep the retention windows 24 h / 7 days? (recommended: yes)

## Virtual gifts — details and sub-decisions

Catalogue (prices in Diamonds): Rose 1,500 · Teddy Bear 5,000 · Watch 10,000 · Gold Ring 15,000 · Diamond Ring 25,000 · Sports Car 50,000 · Crown 100,000 · Yacht 150,000 · Rocket 200,000 · Castle 300,000.

Earnings follow the call conversion (16,670 Diamonds → 10,000 Beans), no gift commission; the 5:4 model is not active.

If gifts are to be turned on later, these need answers (`docs/gifts/VIRTUAL_GIFTS.md` §9, register B-G1…B-G6):

| # | Question | Today (built) | My recommendation |
|---|---|---|---|
| B-G2 | Same conversion as calls? | Yes | Yes |
| B-G3 | May promotional (free) Diamonds be gifted? | Yes, flagged | **No** — otherwise free Diamonds can be farmed into host Beans and paid out |
| B-G4 | Limits | 6 gifts per call per minute; 1,000,000 D per 24 h | Keep 6/min; **lower the daily cap to 300,000 D**, and 50,000 D for accounts under 7 days old |
| B-G5 | Chargeback clawback of gift Beans | Not built (same gap as calls) | Must be built first (#15) |
| B-G6 | Play policy review | Not done | Do it before turning on |
| — | Sound | Silent celebrations | Silent for now |
| — | Artwork | Emoji + procedural animation | Emoji for now |

Changing B-G3 or B-G4 is a small backend change plus tests; I will make it only after you decide.

## Your answers

Reply with, for example: "Chat on, arrival photos on, gifts off; B-G3 no; B-G4 300k/50k".
