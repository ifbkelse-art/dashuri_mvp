# dashuri.in: domain setup plan

**Date:** 10 December 2026
**Status:** PLAN ONLY.
- No DNS, nameserver, GCP, Firebase, Netlify, Razorpay or app change has been made.
- Every action in §9 needs the founder's approval first.

**Source:**
- Hostinger API, read-only operations: domain list, domain details, DNS records, WHOIS profile.
- The repository.
- Google Cloud documentation, read 10 Dec 2026.

---

## 1. Registration verification

| Item | Value (read 10 Dec 2026) |
|---|---|
| Domain | `dashuri.in` |
| Status | **active** |
| Registered | 10 Dec 2026 06:39 UTC |
| Expires | **10 Dec 2028** (2 years) |
| Transfer lock | Locked. The 60-day transfer lock ends 8 Feb 2027 (normal for new registrations). |
| Nameservers | `apollo.dns-parking.com`, `athena.dns-parking.com` (Hostinger's default DNS; the zone is managed in Hostinger) |
| Registrant | The founder's Hostinger account, default WHOIS profile. Entity type **individual**, company field "Not Applicable", country IN. Contact e-mail **verified**. |
| Privacy protection | Off, and not allowed for `.in` (registry rule) |
| Other domains on the account | `indiageo.online`, `bkenterprises.space` (not touched) |

**Note:** the domain is registered to the founder as an individual, not to "BK Enterprises".
- That is valid for a proprietorship, because the proprietor is the legal person.
- If Razorpay, Google (organisation account / D-U-N-S) or a CA prefers the business name on WHOIS, the WHOIS company field can be updated later. That is a registrant-contact change and needs approval.

## 2. Existing DNS inventory (Hostinger zone)

| Name | Type | Value | TTL | What it is | Affected by the plan? |
|---|---|---|---|---|---|
| `@` | A | `2.57.91.91` | 50 | Hostinger's parking page | **Yes, replaced** by the website host's address |
| `www` | CNAME | `dashuri.in.` | 300 | Points www at the parked apex | **Yes, replaced** by the website host's target |
| `@` | TXT | `"v=spf1 -all"` | 3600 | SPF: this domain sends **no** e-mail | Kept now (see §7 E-mail) |
| `@` | MX | `0 .` | 3600 | "Null MX": this domain receives **no** e-mail | Kept now (see §7) |
| `_dmarc` | TXT | `"v=DMARC1; p=reject"` | 3600 | Reject any mail claiming to be from dashuri.in | Kept now |

There are no CAA records, so any public certificate authority may issue certificates. This allows both Let's Encrypt (Netlify) and Google Trust Services (Firebase) without changes.

## 3. What exists today, and where each subdomain should point

| Hostname | Purpose | Current home in the project | Proposed home | Cost |
|---|---|---|---|---|
| `dashuri.in` | Website + web app (`/app/`) | Netlify site `dashuri.netlify.app` (`apps/website`, which builds the web app into `/app/`) | **Netlify custom domain** on the same site | Free (Netlify plan as today) |
| `www.dashuri.in` | Redirect to apex | none | Netlify domain alias; Netlify redirects www → apex with 301 automatically when the apex is primary | Free |
| `api.dashuri.in` | Production API | Cloud Run `dashuri-api` (asia-south1), `https://dashuri-api-72063431127.asia-south1.run.app` | **Firebase Hosting site with a rewrite to Cloud Run** (§4) | Free tier; usage above it is billed per GB |
| `admin.dashuri.in` | Staff console | Firebase Hosting site `dashuri-admin` (`dashuri-admin.web.app`, project dashuri-prod) | **Firebase Hosting custom domain** on the same site | Free |
| `help.dashuri.in` | Support site | No separate help site; `/contact/` page on the website | Netlify domain alias on the same site, redirected to `https://dashuri.in/contact/` (later a real help section) | Free |

## 4. Mapping `api.dashuri.in` to Cloud Run

**Cloud Run's own domain mapping is not available in asia-south1.**
- Google's Cloud Run locations page lists the regions that support domain mapping, and asia-south1 (Mumbai) is not one of them.
- The feature is also **Preview**, and Google says it is not production-ready.
- Google points other regions to a load balancer or Firebase Hosting.

**Options:**

| Option | How | Cost | Pros | Cons | Verdict |
|---|---|---|---|---|---|
| A. Global external Application Load Balancer + serverless NEG + Google-managed certificate | New LB, forwarding rule, static IP, certificate | **Paid every month** (the forwarding rule is billed hourly), plus data processing | Full control, Cloud Armor possible | New infrastructure and a fixed monthly bill; breaks the "minimal cost" rule | Not now |
| B. **Firebase Hosting rewrite** to Cloud Run (`"rewrites": [{"source": "**", "run": {"serviceId": "dashuri-api", "region": "asia-south1"}}]`) in a new Hosting site, e.g. `dashuri-api-gw`, with custom domain `api.dashuri.in` | One new Hosting site in project dashuri-prod (Firebase is already used there) | Free tier, then per-GB transfer | Free, Google-managed TLS, uses the existing project and CLI; Cloud Run unchanged | Hosting proxy limits: **60-second request timeout**; only the cookie named `__session` is passed (the API uses bearer tokens, so this is fine); responses may be cached unless `Cache-Control: private`/`no-store` (to verify the API sends it); client IP arrives in `X-Forwarded-For` (rate limiting must read it correctly) | **Recommended**, after a dev test |
| C. Keep `run.app` only | No change | Free | Zero risk | No branded API name | Acceptable meanwhile |

**Recommendation:**
- Keep the `run.app` URL as the API address for the Android app and every existing integration: Razorpay webhooks, Play RTDN audiences, Cloud Scheduler OIDC audience, SMS hook. **It never changes and never stops working.**
- Add `api.dashuri.in` through option B as an *additional* name, after testing the same setup on the dev project.

**Notes:**
- The website does not need `api.dashuri.in` at all. Netlify already proxies `/api/*` to the API (`apps/web/README.md`), so the browser calls same-origin `https://dashuri.in/api/...`.
- `JOBS_TICK_AUDIENCE`, `PLAY_RTDN_AUDIENCE` and `SMS_HOOK_AUDIENCE` are tied to the run.app URL. They must **not** be pointed at `api.dashuri.in`.

## 5. SSL/TLS plan

| Hostname | Certificate | Issued by | Renewal |
|---|---|---|---|
| `dashuri.in`, `www`, `help` | Netlify-managed | Let's Encrypt | Automatic |
| `admin`, `api` (option B) | Firebase Hosting-managed | Google Trust Services | Automatic |
| `run.app` | Google-managed (unchanged) | Google | Automatic |

- HTTPS only. Netlify and Firebase both redirect HTTP to HTTPS.
- HSTS is already sent by the website (`max-age=31536000`, from `apps/website/src/headers.mjs`). **Do not add `includeSubDomains` or preload** until every subdomain serves HTTPS.
- Certificates can only be issued once DNS points at the host. Expect up to about 24 hours per name (usually minutes).
- CAA (optional, later): if added, it must allow both `letsencrypt.org` and `pki.goog`. Otherwise renewals fail.

## 6. Website deployment plan (`dashuri.in`, `www`, `help`)

1. In Netlify, open the existing Dashuri site → Domain management:
   - add `dashuri.in` as the **primary domain**;
   - add aliases `www.dashuri.in` and `help.dashuri.in`.
2. In Hostinger DNS, use Netlify's values as Netlify shows them at that time (confirm on screen):
   - `@` A → Netlify's load-balancer IP (Netlify documents `75.2.60.5`). This **replaces** the parking A `2.57.91.91`.
   - `www` CNAME → `<site>.netlify.app` (replaces the CNAME to the apex).
   - `help` CNAME → `<site>.netlify.app` (new).
3. Netlify provisions certificates, and `www` redirects to the apex.
4. Add a redirect in the website build: `help.dashuri.in/*` → `https://dashuri.in/contact/` (301). This is a code change, subject to approval.
5. Repository follow-ups (code, separate approval):
   - website `site.mjs` canonical URL and sitemap;
   - Play listing website URL;
   - privacy-policy URL in the Play Console (keep the old one working);
   - Razorpay website URL (a payment setting, needs separate approval);
   - Supabase Auth redirect / site URL, if used by the web app.

## 7. Admin and support subdomains

- **`admin.dashuri.in`:**
  - Firebase console → Hosting → site `dashuri-admin` → Add custom domain. Firebase shows a TXT verification record plus A records. Add them in Hostinger.
  - Then add `https://admin.dashuri.in` to:
    1. **`ADMIN_ORIGINS`** on the production API. This is a production env change and needs approval. Without it the console's API calls are refused by CORS.
    2. Firebase Authentication → Authorized domains, so staff sign-in works there.
  - Keep `dashuri-admin.web.app` working in parallel until staff have switched.
  - The console already sends `X-Robots-Tag: noindex` and `X-Frame-Options: DENY`.
  - Safer alternative: **leave the admin console on `dashuri-admin.web.app`** and do not publish `admin.dashuri.in` at all. A guessable admin hostname invites scanning. The console is protected by password + authenticator, but there is no benefit to advertising it. **My recommendation is this alternative**, unless a branded admin URL is needed.
- **`help.dashuri.in`:** an alias of the website (§6), redirected to `/contact/` until a help centre exists.
- **E-mail:**
  - The zone currently says this domain sends and receives **no e-mail** (SPF `-all`, null MX, DMARC reject).
  - Support stays on `contact.dashuri@gmail.com` (as the website says).
  - If `support@dashuri.in` is wanted later, the three records must be replaced with a mail provider's records. That is a separate decision.
  - Until then, nothing may send mail "from" `@dashuri.in`. Supabase/Firebase auth mails must keep their current sender.

## 8. Risks, dependencies and rollback

| Risk | Mitigation |
|---|---|
| Replacing `@` A and `www` makes the parking page disappear | Intended; nothing else uses it |
| Certificate not yet issued, so the browser warns | Do one name at a time; check `https://` before announcing |
| Admin console blocked by CORS on the new name | Add to `ADMIN_ORIGINS` and Firebase authorized domains first, or don't publish `admin` |
| Hosting proxy limits on `api` (60 s, caching, client IP) | Test option B on dev first; keep run.app as the primary API |
| Accidentally pointing webhooks, RTDN or scheduler audiences at the new name | Explicitly out of scope; they stay on run.app |
| The mail records are deleted by a "reset" | Never use the Hostinger DNS reset or forwarding features (they replace records) |
| Nameserver change | Not needed; never change them |

**Rollback:**
- **DNS:** restore the two original records (`@` A `2.57.91.91` TTL 50; `www` CNAME `dashuri.in.` TTL 300) and delete any added names. Every original value is listed in §2.
- **Netlify/Firebase:** remove the custom domain; the `*.netlify.app` / `*.web.app` addresses keep working throughout.
- **`ADMIN_ORIGINS`:** remove the added origin.

Lower the TTL of the records to be changed (to 300) a day before, so changes and rollbacks spread quickly.

## 9. Exact actions requiring the founder's approval (in suggested order)

1. **Netlify:** add `dashuri.in` (primary), `www.dashuri.in` and `help.dashuri.in` to the existing site. The founder does this, or I do it once access is approved.
2. **Hostinger DNS (one call, `overwrite=true` only for these names):**
   - `@` A → Netlify IP (replaces `2.57.91.91`);
   - `www` CNAME → `<site>.netlify.app`;
   - `help` CNAME → `<site>.netlify.app` (new).
   - The mail records stay untouched. I will run Hostinger's *validate* operation first and show the result.
3. **Website code:** canonical URL, sitemap and `help` redirect (commit/deploy approvals as usual).
4. **Decision:** publish `admin.dashuri.in` or keep `dashuri-admin.web.app`. If publishing:
   - Firebase custom domain;
   - Hostinger TXT and A records;
   - `ADMIN_ORIGINS` env change on production;
   - Firebase authorized domain.
5. **Decision:** `api.dashuri.in` through a Firebase Hosting rewrite:
   - first a dev test (new Hosting site in the dev project);
   - then a production Hosting site;
   - then the Hostinger records Firebase shows.
6. **Later, separate approvals:**
   - Razorpay website URL;
   - Play listing website / privacy-policy URL;
   - e-mail on the domain;
   - WHOIS company name.

None of the above changes nameservers, the run.app URL, Cloud Run, payment settings or Secret Manager.

## Sources

- Hostinger API (read-only): domain list, domain details, DNS records, WHOIS profile, 10 Dec 2026.
- Cloud Run custom domains: https://docs.cloud.google.com/run/docs/mapping-custom-domains
- Cloud Run locations (domain-mapping regions): https://docs.cloud.google.com/run/docs/locations
- Firebase Hosting configuration (rewrites to Cloud Run): https://firebase.google.com/docs/hosting/full-config
