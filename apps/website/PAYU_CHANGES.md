# PayU review changes (29 Nov 2026) — TEMPORARY, NOT COMMITTED

These website edits were made only for PayU's merchant review. Plan: after PayU approves, revert to the original site.
The base is the last commit (HEAD 71385f3); nothing here is committed.

## What changed
- **About us** (`/about/`): new page; shows Udyam number (`udyam` in `src/site.mjs`).
- **Pricing** (`/pricing/`): new page with the 6 Diamond packs (provisional seed prices, check against Play Console) and a Buy Diamonds button.
- **Buy Diamonds** (`/buy/`): new "Web checkout coming soon, use the app for now" page. Never link it from the Android app.
- **Shipping & Delivery** (`/shipping/`) and **Cancellation** (`/cancellation/`): new policies.
- **Terms**: Diamonds clause mentions planned website purchases.
- **Refunds**: new "Website purchases (once web checkout is available)" section.
- **Home**: "added as soon as your payment is confirmed" wording.
- **Contact + footer**: business address and phone; nav gets About us and Pricing.
- Files: `src/pages.mjs`, `src/legal.mjs`, `src/site.mjs`, `build.mjs`, `README.md`.

## Revert after approval
Full copy of the diff: `payu-review-changes.patch` (this folder).

```sh
cd apps/website
git checkout -- .          # restores the original site (discards ALL uncommitted edits here)
rm PAYU_CHANGES.md payu-review-changes.patch
```
To re-apply later: `git apply payu-review-changes.patch`.
