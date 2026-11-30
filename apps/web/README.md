# Dashuri web app

**Current mode (30 Nov 2026): frontend-only DEMO.** The founder chose a demo with sample data in the browser, for payment-provider review, and asked that the backend and the Android app stay untouched. Build it with `node apps/website/build-with-app.mjs --demo` (no settings needed; no real key or URL is bundled). Every screen shows a DEMO banner, sign-in takes any 10-digit number with code `123456`, and the checkout page says it is not PayU. The earlier live-API wiring (`Api` class, Supabase login, PayU form post) is still in the code and is used when VITE_DEMO is not set. Local demo: `npm run dev:demo`. A saved copy of the reverted backend PayU rail is in the session scratchpad only.

The customer app in a browser (React + Vite + TypeScript), served at `/app/` on the same site as the policy pages. It is a **second frontend on the same backend**: same Go API, same Supabase phone login, same wallet and ledger, same PayU rail. It adds no endpoints and keeps no business logic of its own.

## What it covers
Sign-in (Supabase phone code, including the Supabase test numbers) → age gate → profile → community rules (the same order as the Android app) → Discover (search, Verified filter, host profile) → Messages (threads, send) → Wallet (balances, ledger) → Buy Diamonds (priced packs, PayU hosted checkout, confirmed/pending/failed result) → Profile (edit, privacy and consents, blocked people, data copy, account deletion, every policy). Report and block are on host profiles.

## Not in the web app (yet)
Video calls (the call button is disabled and says so), host mode and onboarding, ID verification screens, photo upload, push notifications, reels and gifts. Say this plainly to anyone reviewing it.

## Run locally
```sh
cd apps/web && npm install
# .env.local (git-ignored): VITE_API_BASE_URL=/api, VITE_SUPABASE_URL, VITE_SUPABASE_PUBLISHABLE_KEY, DEV_API_TARGET=<API url>
npm run dev     # http://localhost:5175/app/  (the dev server proxies /api to DEV_API_TARGET)
npm test && npm run typecheck
```

## Ship it with the website
`apps/website/build-with-app.mjs` builds the static site and this app into one `dist/`. Put the settings in `apps/web/.env.production.local` (git-ignored; `API_PROXY_TARGET` is the API URL). With `VITE_API_BASE_URL=/api` the site proxies `/api/*` to the API through Netlify, so no CORS change is needed. It refuses to build without the settings, so a "Not configured" page cannot ship. Then drag `apps/website/dist` onto the Netlify Deploys page.

## Payments
"Pay with PayU" appears only when the server lists the `payu` rail (`PAYU_ENABLED` plus credentials). The result page shows the order's state from the server; a redirect alone never credits anything.
