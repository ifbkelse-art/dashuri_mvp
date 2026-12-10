# Dashuri: Google Play commission and alternative monetisation strategy

**Date:** 10 December 2026
**Status:** research and strategy only. No code, configuration, Play Console or payment setting was changed to produce it.
**For:** the founder, BK Enterprises
**Method:**
- Read the repository and the production configuration, and ran read-only production database queries (counts and fee rates only, no customer data).
- Read the Play Console in the browser without changing anything.
- Read the official Google pages listed in §12, all on 10 Dec 2026. None shows a "last updated" date, so each conclusion is tied to the page text as read on that day.

**How classifications are used (see §9):**
- **CONFIRMED PERMITTED:** an official page says so directly.
- **CONDITIONALLY PERMITTED:** permitted only if stated conditions are met or approval is granted.
- **UNCERTAIN:** official text does not answer the question.
- **NOT PERMITTED:** conflicts with explicit policy text.

---

## 1. Executive summary

1. **Diamonds are an in-app virtual currency.** Google's Payments policy names "virtual currencies" as something that must use Google Play's billing system, unless an exception or a regional programme applies. Selling Diamonds inside the Android app through anything other than Play Billing (or an enrolled Google programme) is **NOT PERMITTED**.
2. **The one-to-one service exception is the wrong tool for Dashuri. It would fail at the Diamond wallet before the question of video calls even arises.**
   - The exception exists only in Google's FAQ. It requires the paid service to be "between two individuals" and not replayable.
   - Its examples are lessons, coaching and specialist advice. Stranger social video chat is not among them. Whether it qualifies is **UNCERTAIN**.
   - The FAQ states that virtual currency sold in the app must use Play Billing. Diamonds also buy gifts, which are plainly digital goods.
   - Applying the exception would need a separate, call-only, rupee-priced payment, which is a different product. It carries real review risk on a personal account the whole business depends on. Not recommended.
3. **A consumption-only Android app is the only route that lowers Google's fee to zero and is supported by Google's own text.**
   - Google's FAQ says "Google Play allows any app to be consumption-only": users log in and use content bought elsewhere.
   - Such apps may tell users, without a link, to buy on the website. Google's own sample wording: "Head to our website to purchase more."
   - Conditions: no purchase button, no link, no webview checkout, no in-app promotion that leads to a payment, and no in-app Play purchase of Diamonds at the same time.
   - Classification: **CONDITIONALLY PERMITTED**.
4. **India's user choice billing lowers Google's fee only by 4 (15 % → 11 % on our tier). It is not available to Dashuri today.**
   - The Play Console shows the BK Enterprises account as a **Personal account**.
   - Its Alternative billing page says "**You're not eligible to enrol at this time**".
   - The newer "billing choice" programme and the external-offers and external-links programmes **do not list India**.
5. **Money:**
   - At every modelled volume, net proceeds (before host earnings and other operating costs) keep about **85.0 %** of net sales on Play Billing and **89.0 %** on user choice with UPI.
   - On the website with Razorpay, they keep **97.2–100 %**: 0 % on the UPI payments seen in production, about 2.8 % with an *illustrative* 2 % card fee plus GST.
   - At ₹10 lakh/month gross that is about **₹1.27 lakh/month** to Google on Play Billing, against ₹0–0.24 lakh/month on the website.
6. **Today's real gaps:**
   - The live +31 app sells Razorpay inside the app outside Google's choice screen. That is NOT PERMITTED. It is already removed in +32's code.
   - The website checkout (`apps/web`) is still a PayU **demo**, so there is no working website purchase path yet.

**Recommendation (§10):** move the Android app to **consumption-only**, with Diamonds sold on the Dashuri website through Razorpay. Keep Play Billing built and its products intact (inactive in the app, not deleted). Pursue organisation-account enrolment in India user choice billing as the fallback if purchase conversion suffers. Ship the website checkout first; the app change is a configuration flag that already exists, plus copy.

---

## 2. Current Dashuri monetisation architecture (from the repository)

| Area | What exists | Where |
|---|---|---|
| Economy V2 | ₹1 = 63 Diamonds when paying Razorpay directly. Google Play gives 85 % of that (≈53.55 D/₹1). 1 Diamond = 0.6 Beans; 200 Beans = ₹1; host share at most 36 %; 5 % withdrawal fee; 7-day Bean hold. | `supabase/migrations/20261210000300_economy_v2.sql` |
| Packs | 8 packs from ₹19 to ₹4,999. Each has `diamonds` (Play) and `direct_diamonds` (Razorpay), e.g. ₹499 = 29,395 D on Play or 34,580 D direct. | same migration |
| Google Play Billing | Server-side verification, token dedup, test-purchase refusal in production, retired-pack crediting, RTDN, voided-purchase poll. Flutter `in_app_purchase_android` 0.5.5 = **Play Billing Library 9.1.0**. | `backend/internal/modules/purchases/service.go`, `adapters/googleplay`, `pubspec.lock` |
| Razorpay | Orders, webhooks, payments snapshot with fee and GST on fee, refunds, disputes, reconciliation; 63 D/₹ "direct" packs. | `modules/purchases/gateway.go`, `adapters/razorpay`, `docs/payments/RAZORPAY.md` |
| User choice billing (India) | Fully built, off. App flag `DASHURI_USER_CHOICE_BILLING` (false in `config/production.json`) puts Play's billing client in user-choice mode. Server channel `play_user_choice` behind `PLAY_ALT_BILLING_ENABLED` (false in prod). Reports go to Google's `externalTransactions` (create, get, refund) within 24 h via job `report-play-alternative-billing`, with retries, an admin retry and overdue errors. GST split needs `PLAY_ALT_BILLING_TAX_BPS` (unset; CA to confirm). | `modules/purchases/altbilling.go`, `play_store_billing.dart` |
| Kill switch for in-app buying | `DASHURI_IN_APP_PURCHASES` (true in prod). When false, **every Buy entry point is hidden** (Discover, Profile, Wallet, pre-call, call summary) and the buy page refuses to pay. | `packages/navigation/lib/src/app_capabilities.dart` |
| Wallet and ledger | Double-entry ledger (`ledger.postings`), idempotent posting, Diamond and Bean accounts, holds, reconciliation jobs (payments 03:00, payouts 03:30, ledger 02:30 IST). | `docs/finance/dashuri_ledger_engineering_spec.md` |
| Payouts | Manual UPI payouts live, RazorpayX ready, 5 % fee. | `modules/payouts` |
| Website / web app | `apps/web` (React) is a **frontend-only DEMO**: sample data, PayU-labelled checkout, no video calls, gifts or reels. | `apps/web/README.md` |
| Production now (read 10 Dec) | `RAZORPAY_ENABLED=true`, `RAZORPAY_WEB_CHECKOUT_ENABLED=true`, `PLAY_ALT_BILLING_ENABLED=false`, `CASHFREE_ENABLED=false`. Live data: 2 Play purchases credited; 4 Razorpay orders, all channel `web` (3 credited, ₹39 in total, all UPI with ₹0 fee); 0 alternative-billing reports. | Cloud Run, read-only SQL |

Calls are one-to-one and live. The code has no call-recording or replay feature. Moderation samples frames for nudity checks (Stream / Sightengine), which is not replay.

---

## 3. Official policy analysis

**What must use Play Billing.** The Payments policy covers apps that require or accept payment for in-app features, digital content or goods. Its listed examples include **virtual currencies**.

**Exceptions in the policy text:**
- physical goods and physical services;
- credit-card or utility bills;
- peer-to-peer payments;
- auctions;
- tax-exempt donations;
- gambling content.

**Exceptions in the FAQ:**
- the one-to-one paid-service exception (§4);
- regulated clinical services;
- insurance and investments;
- gift cards;
- earned loyalty points;
- peer tips where 100 % goes to the creator and no content or access is granted;
- goods usable only outside the app.

None covers selling a virtual currency inside the app.

**Anti-steering (Payments policy, section 4).**
- The rule: "apps may not lead users to a payment method other than Google Play's billing system".
- The prohibited routes include:
  - the store listing;
  - in-app promotions related to purchasable content;
  - "in-app webviews, buttons, links, messaging, advertisements, or other calls to action".
- **Exceptions:** enrolled regional programmes, under sections 8 and 9.
- **For India:** only the user choice / alternative billing programme exists. India is not listed for external offers (EEA), US external content links, or the 2026 billing choice programme (AU, EEA, JP, UK, US).

**Virtual currency (section 5):** in-app virtual currencies may only be used in the app they were bought for.

**Consumption-only (FAQ):**
- "consumption-only means that any product(s) or service(s)… cannot be purchased from within the app".
- Any app may be consumption-only, and users may access content paid for somewhere else.
- Such apps "may choose to provide additional information about purchasing options without direct links".
- What is not allowed: directly linking to a page that could lead to an alternate payment method, or language that encourages buying the digital item outside the app.
- Administrative links (account, privacy, help) are allowed if they do not lead to a payment method.

**Points the official pages do not address:**
- showing a balance;
- email or notification channels outside the app;
- mixed-use virtual currency.

These are marked UNCERTAIN where they matter.

---

## 4. One-to-one online paid services exception

**Source:** the FAQ, "Understanding Google Play's Payments policy". The policy text itself does not contain this exception.

**Conditions:**
1. the paid service is "between two individuals";
2. it is "not available for replay afterwards… in any Play-distributed app".

**Examples:** education or hobby classes; health coaching (trainer, counselling); specialist advisory services (excluding customer support).

| # | Question | Finding | Classification |
|---|---|---|---|
| 1 | Does it apply to stranger video chat? | Not named. The examples are professional or instructional services. Social or companionship chat with strangers is not addressed. | UNCERTAIN |
| 2 | Must both participants be individuals? | Yes, "between two individuals". Dashuri hosts are individuals; Dashuri the company is the seller of Diamonds. | Condition stated |
| 3 | Must calls be live and not recorded? | They must not be "available for replay" in any Play-distributed app. Dashuri does not record calls. | Met (by design today) |
| 4 | Does replay change eligibility? | Yes. A replay feature would remove the exception. | Explicit |
| 5 | Do virtual gifts affect eligibility? | Gifts are digital goods and are not a 1:1 service. They are not covered. | NOT covered |
| 6 | Do host earnings or commissions matter? | Not addressed. Examples like paid lessons imply a commission platform is fine; the text does not say so. | UNCERTAIN |
| 7 | Can a Diamond wallet pay for qualifying services? | The FAQ: if points "or other types of virtual currency are sold in-app, Google Play's billing system must be used". A Diamond wallet sold in the app outside Play conflicts with this. | NOT PERMITTED as a wallet |
| 8 | Can the same Diamonds buy non-qualifying goods? | Not addressed. Combined with #7 and #5, a shared currency cannot be sold outside Play inside the app. | NOT PERMITTED (inference) |
| 9 | Are separate balances or categories needed? | Any use of the exception would need a **separate, direct per-call payment in rupees**, kept apart from Diamonds and gifts. That is a different product and ledger flow. | UNCERTAIN (and costly) |
| 10 | Does it cover the whole economy? | No. At most it covers call payments. Gifts, reels and the Diamond currency stay under Play rules. | NOT for the whole economy |

**Conclusion:** the exception cannot cover Dashuri's current economy. A call-only rupee payment model is UNCERTAIN, needs a different product, and risks a policy action against the only (personal) developer account. **Not recommended.**

---

## 5. Consumption-only model

**The model:**
- Diamonds are bought on the Dashuri website with Razorpay.
- The user signs in to the Android app with the same phone account.
- The server balance appears in the app and is spent on calls and gifts.
- Hosts earn Beans and withdraw as today.

| Question | Finding | Classification |
|---|---|---|
| Is the model permitted in India? | "Google Play allows any app to be consumption-only". This is global, not tied to a regional programme. | CONDITIONALLY PERMITTED |
| Can users access purchases made outside the app? | Yes, the FAQ gives the log-in-and-use example. | CONFIRMED PERMITTED |
| Can the Diamond balance be shown? | Not addressed explicitly. Showing an account's existing balance is accessing content bought elsewhere, not a purchase or a call to action. | UNCERTAIN (low risk if purely informational) |
| Can purchase history be shown? | Not addressed. Same reasoning as the balance. Keep it free of links or "buy again" actions. | UNCERTAIN (low risk) |
| Must in-app purchase buttons be removed? | Yes. Consumption-only means it "cannot be purchased from within the app". | Required |
| External purchase links? | Not allowed: no direct links to a page that could lead to payment. | NOT PERMITTED |
| Mentioning the website or showing its address? | Allowed as information without a direct link. Google's examples use "Go to our website…" wording. A plain-text address (not tappable) fits "without direct links". | CONDITIONALLY PERMITTED |
| A message like "Recharge on our website"? | Matches Google's sample "Head to our website to purchase more." | CONDITIONALLY PERMITTED |
| Must the app be free of all purchase calls to action? | Free of links, buttons, webviews and promotions that lead to payment. Neutral informational text is allowed. Avoid discount or price claims in the app (they may be read as encouraging). | Conditional |
| Directing users by email or SMS outside the app? | Section 4 lists in-app and listing channels. Communication outside the app is not addressed on the pages read. | UNCERTAIN (confirm before relying on it) |
| Directing users by push notification? | Push is delivered by the app. Treat it as in-app messaging, so no purchase prompts. | Treat as NOT PERMITTED |
| Can externally bought currency be used in the app? | This is the consumption-only example ("content paid for somewhere else"). Section 5's single-app rule is met: Diamonds are used only in Dashuri. | CONDITIONALLY PERMITTED |
| Coexistence with host earnings and gifts? | Spending and earning happen on the server. Payouts are physical money to hosts, not a Play purchase. Nothing on the pages restricts this. | No conflict found |
| Store listing mentioning website purchase? | The listing is a prohibited steering route. | NOT PERMITTED |

**Distinctions that matter:**

| Category | Meaning | Status in India |
|---|---|---|
| Accessing externally purchased content | Using Diamonds bought on the website | Permitted (consumption-only) |
| Telling users where to buy (no link) | "Recharge on our website" | Permitted only in a consumption-only app |
| Leading users to external payment (links, buttons, webview) | Tappable link or button | NOT PERMITTED (no India external-link programme) |
| Offering external purchase inside the app | Razorpay checkout in the app | Only through enrolled user choice billing |
| External promotion (email, ads, website) | Marketing outside the app | Not addressed on the pages read (UNCERTAIN) |

**Important:** an app that sells Diamonds through Play Billing **and** tells users to buy on the website is steering, which is **NOT PERMITTED**. Consumption-only means no in-app purchase at all.

---

## 6. India alternative billing (user choice billing)

| Item | Official finding | Dashuri status |
|---|---|---|
| Programme | User choice billing for mobile and tablet users in India, offered **alongside** Play Billing. Google renders the choice screen through the client APIs. | Built, off |
| Eligibility | India page: an app or game offering alternative billing to India users. Does not mention personal or organisation accounts or D-U-N-S. Play Console's enrolment checklist says "Register your organisation as a business, if applicable". | Play Console: **Personal account**; "**You're not eligible to enrol at this time**" |
| D-U-N-S | Not mentioned on the programme pages. It is part of Google's organisation-account verification. | D-U-N-S requested earlier (project notes) |
| Enrolment | Manage account → Alternative billing: accept Terms of Service, payment profile, **certify PCI DSS**, provide a **fraud-report** route, integrate APIs, opt the app in, upload payment-method logos (192×20 dp PNG). | Not started (blocked) |
| Play Billing Library | User choice needs 5.2 or higher (alternative-only 6.2.1 or higher). The 2026 billing choice programme needs 9.1 or higher. | 9.1.0 ✔ |
| Reporting | All authorised transactions within **24 hours**, using `externalTransactions` with pre-tax and tax amounts and `userTaxAddress` (India needs `administrativeArea`). Manual reporting is being sunset. | Built ✔ |
| Refunds | API refund (full or partial with pre-tax amount). No deadline stated; "governed by programme guidelines". | Built ✔ |
| Service fee | Play rate **reduced by 4%**. Google's FAQ example: 15 % → 11 %. Invoiced monthly; the fee is based on paid India transactions. | Model uses 11 % |
| Standard fee (comparison) | 15 % on the first US$1M a year, 30 % above, for the 15 % tier. Subscriptions 15 %. | 15 % tier assumed |
| GST | For India-based developers, the developer determines GST on its sales and pays applicable tax on Google's service fees. Google, as marketplace intermediary, deducts withholding tax or GST TCS "if any" on Play purchases. On alternative billing sales, Google "collects from you the applicable taxes" and remits them. The pages do not say whether the fee base excludes GST. | CA to confirm (rate, fee base, input credit) |
| PCI DSS | Developer certifies compliance. Razorpay is PCI DSS compliant for the card side; our duty is the certification and not storing card data (we don't). | To certify at enrolment |
| Fraud reporting | Must give users a way to report fraudulent transactions. | Needs a visible route (support and report form) |
| Alternative-billing-only in India | Listed only for the EEA. Not available in India. | n/a |
| India in the 2026 "billing choice" programme | Not listed (AU, EEA, JP, UK, US only). | n/a |

**Financial difference, standard versus user choice:**
- Google's fee drops by 4 points of net sales.
- The alternative's processor fee is added: 0 % on UPI as observed, more on cards.
- Users can still pick Play on the choice screen, so the real saving is 4 points × the share who choose Razorpay.

---

## 7. Financial comparison

**Assumptions, all labelled:**
- **[A1]** Customer prices include GST at **18 %** (`gstIncludedInPrice=true` in the finance assumptions). The rate is to be confirmed by the CA.
- **[A2]** Google's fee is applied to the **pre-GST** price. Official pages do not say this for India.
- **[A3]** Play fee 15 % (first US$1M a year). At ₹50 lakh/month, annual sales are ₹6 crore, which is below US$1M at any exchange rate above ₹60/US$. User choice is 11 %.
- **[A4]** Razorpay: **0 %** is what production shows for UPI (3 of 3 captured payments, ₹0 fee). "Card mix 2 %" is an **illustrative** figure, not Razorpay's contracted rate; confirm with the Razorpay agreement. GST at 18 % is added on the Razorpay fee.
- **[A5]** User choice assumes 100 % of users pick Razorpay (best case for B).
- GST on Google's fee (developer-paid) is left out of net proceeds because it is normally creditable for a GST-registered business. The CA should confirm.
- "Net proceeds" = net sales (after output GST) − Google fee − Razorpay fee incl. GST. This is **before** host earnings, payout fees, infrastructure and other costs.
- Output GST is a tax collected for the government, **not revenue**.

| Monthly sales incl. GST | Output GST (not revenue) | Net sales | A: Play Billing 15 % | B: User choice 11 % + UPI 0 % | B: 11 % + card 2 % | C: Website, UPI 0 % | C: Website, card 2 % |
|---|---|---|---|---|---|---|---|
| ₹1,00,000 | ₹15,254 | ₹84,746 | ₹72,034 | ₹75,424 | ₹73,064 | ₹84,746 | ₹82,386 |
| ₹5,00,000 | ₹76,271 | ₹4,23,729 | ₹3,60,169 | ₹3,77,119 | ₹3,65,319 | ₹4,23,729 | ₹4,11,929 |
| ₹10,00,000 | ₹1,52,542 | ₹8,47,458 | ₹7,20,339 | ₹7,54,237 | ₹7,30,637 | ₹8,47,458 | ₹8,23,858 |
| ₹25,00,000 | ₹3,81,356 | ₹21,18,644 | ₹18,00,847 | ₹18,85,593 | ₹18,26,593 | ₹21,18,644 | ₹20,59,644 |
| ₹50,00,000 | ₹7,62,712 | ₹42,37,288 | ₹36,01,695 | ₹37,71,186 | ₹36,53,186 | ₹42,37,288 | ₹41,19,288 |
| **Share of net sales kept** | | | **85.0 %** | **89.0 %** | **86.2 %** | **100 %** | **97.2 %** |

Google's fee alone, A vs C, is ₹12,712 / ₹63,559 / ₹1,27,119 / ₹3,17,797 / ₹6,35,593 a month at the five volumes.

**Economy V2 is not changed by any model.** Diamonds per rupee already differ by rail: Play 53.55 D/₹, direct 63 D/₹. For each ₹1,000 gross:
- Play issues 53,550 D, so the maximum host Bean liability is ₹160.65 if every Diamond is spent on calls.
- Razorpay issues 63,000 D, so the maximum host Bean liability is ₹189.00.

Moving buyers from Play to the website therefore raises host liability per rupee by ₹28.35 per ₹1,000. That is far less than the ₹127 per ₹1,000 gross (on pre-GST ₹847) saved in Google fees. The existing direct-pack bonus already passes part of the saving to customers.

**Not modelled:** conversion loss when buying moves out of the app. It is the decisive unknown (§13).

---

## 8. Technical implementation impact

| Component | A: Play only in app | B: User choice | C: Consumption-only + website | D: Split categories (1:1 calls) |
|---|---|---|---|---|
| Android purchase screen | Reuse (+32 as built) | Reuse; set `DASHURI_USER_CHOICE_BILLING=true` | Set `DASHURI_IN_APP_PURCHASES=false` (hides every Buy entry). Add informational "Recharge on our website" text with **no link**. Wallet shows balance and history. | New per-call rupee payment flow; separate from Diamonds |
| Razorpay checkout | Website only | In-app through Google's choice screen (built) | Website only | New "call payment" order type |
| Play Billing | Reuse | Reuse | Keep code and products; inactive in the app (do **not** delete) | Reuse for Diamonds and gifts |
| User choice and reporting | Unused | Reuse; set `PLAY_ALT_BILLING_ENABLED`, `PLAY_ALT_BILLING_TAX_BPS` | Unused (kept) | Unused |
| Website (`apps/web`) | Build real Razorpay checkout (optional) | Optional | **Required:** replace the PayU demo with live sign-in, packs and Razorpay checkout on the existing `web` channel. Server endpoints exist (`gateway.go`, `RAZORPAY_WEB_CHECKOUT_ENABLED`). | Optional |
| Backend | No change | Config only | No code change expected. Keep `RAZORPAY_WEB_CHECKOUT_ENABLED=true`. Consider refusing `web` orders from the Android app user-agent (defence in depth). | New order type, new ledger flow, new reconciliation |
| Ledger | Unchanged | Unchanged (`play_user_choice` already posts) | Unchanged (`web` already posts) | New flows, highest risk |
| Host earnings | Unchanged | Unchanged | Unchanged (Beans from spent Diamonds) | Split: calls paid in rupees vs Diamonds |
| Refunds and disputes | Play refunds and voided purchases (built) | Razorpay refunds + Google refund report (built) | Razorpay refunds, disputes, reconciliation (built) | New |
| Admin finance | Unchanged | Shows user-choice sales and fee estimates (built) | Shows web sales (built) | New views |
| Enrolment | None | Organisation account + Google enrolment | None (policy compliance only) | None, but high review risk |

Reusable as-is in C: Razorpay adapter, webhooks, reconciliation, refunds, ledger, wallet, payouts, admin finance, and the `inAppPurchases` kill switch.
Needs building in C: the live website purchase flow, and the in-app informational text.

---

## 9. Compliance risk matrix

| Approach | Google fee | Classification | Key evidence | Main risk |
|---|---|---|---|---|
| A. Play Billing for all in-app Diamond purchases | 15 % | **CONFIRMED PERMITTED** | Payments policy section 2 | Cost |
| A + Razorpay tab in the app outside Google's screen (live +31) | 0 % (unreported) | **NOT PERMITTED** | Payments policy sections 2 and 4 | Rejection or suspension of the personal account |
| B. India user choice billing | 11 % (+ Razorpay) | **CONDITIONALLY PERMITTED** (enrolment) | India page; Play Console "not eligible" | Blocked until an organisation account exists |
| C. Consumption-only app + website Razorpay | 0 % (+ Razorpay) | **CONDITIONALLY PERMITTED** | Payments FAQ, consumption-only | Conversion; any link or button would break it |
| C + plain-text "Recharge on our website" | 0 % | **CONDITIONALLY PERMITTED** | FAQ sample wording | Wording must stay neutral, with no link |
| C + showing balance and history | n/a | **UNCERTAIN** (low) | Not addressed | Keep it free of actions |
| C + email or SMS promotion outside the app | n/a | **UNCERTAIN** | Not addressed on the pages read | Confirm with Google before relying on it |
| A + "cheaper on our website" in the app | n/a | **NOT PERMITTED** | Section 4 anti-steering | Steering |
| D. 1:1 exception for calls (separate rupee payment) | 0 % on calls | **UNCERTAIN** | FAQ 1:1 conditions; social chat not an example | Review risk; rebuild |
| D. 1:1 exception applied to Diamonds or gifts | n/a | **NOT PERMITTED** | FAQ: virtual currency sold in-app needs Play Billing | Policy action |
| E. External offers or links programme | n/a | **NOT AVAILABLE in India** | Programme pages list EEA, US, AU, JP, UK | n/a |

---

## 10. Recommended business model

**Model C: consumption-only Android app, with Diamonds sold on the Dashuri website through Razorpay.** Keep Play Billing and user choice billing built and ready, but inactive in the app.

**Why:**
- It is the only path that is both supported by Google's own text and removes Google's fee: about 15 points of net sales, worth ₹1.27 lakh a month at ₹10 lakh gross.
- It reuses nearly everything already built.
- It keeps Razorpay as the money rail.
- It needs no Google enrolment, which the personal account cannot get.

**What it costs:**
- Buying leaves the app, so some users will not complete a purchase.
- The website checkout must be built properly first.

**Fallback:** if measured conversion loss outweighs the saving, return to in-app selling under **B (user choice billing)** once the organisation account is verified. That gives an 11 % fee, with the user choosing on Google's screen.

**Dual billing in practice:**
- The customer still chooses how to pay: UPI, cards or netbanking through Razorpay on the website.
- Play Billing remains switchable back on with one build flag.
- Play products are kept, not deleted.

**Conditions that must hold for C to stay compliant:**
- no buy button;
- no tappable link, URL button or webview to checkout;
- no in-app price or discount claims;
- no purchase prompts in push notifications;
- no store-listing mention of website purchase;
- administrative links only to non-payment pages.

---

## 11. Implementation roadmap (each step needs separate approval)

1. **Now (independent of this strategy):**
   - Replace the live +31 build, which has the non-compliant in-app Razorpay tab, with +32 (Play only in the app).
   - Or ship C directly once step 3 is ready.
2. **Legal and tax:**
   - CA confirms the GST rate, the fee base and input-credit treatment.
   - Confirm Razorpay's contracted card and UPI rates.
3. **Website checkout (`apps/web`):**
   - Turn the demo into the live app: Supabase phone sign-in, pack list with `direct_diamonds`, Razorpay checkout on the existing `web` channel, and a result page that reads order state from the server.
   - Test end to end on dev, then prod with a ₹1 pack.
4. **App copy:**
   - In the Wallet and on a disabled Buy area, plain text: "Recharge Diamonds on our website" (no link), in the tone of Google's sample wording. The only public site in the repo is `dashuri.netlify.app`; decide whether to show an address at all, and if so use a proper domain.
   - Remove any in-app price or discount mentions.
5. **App build:** `DASHURI_IN_APP_PURCHASES=false` and `DASHURI_USER_CHOICE_BILLING=false`.
6. **Store listing check:** no mention of buying on the website.
7. **Release and measure:**
   - Closed track first.
   - Measure website purchases per active user against the Play baseline.
8. **Fallback track:**
   - Organisation account (D-U-N-S) → enrolment in India user choice billing → set the tax BPS → `PLAY_ALT_BILLING_ENABLED=true` → app with `DASHURI_IN_APP_PURCHASES=true` and `DASHURI_USER_CHOICE_BILLING=true`.
   - At that point the in-app "Recharge on our website" text must be removed again (steering).

---

## 12. Official sources (read 10 Dec 2026)

- Payments policy: https://support.google.com/googleplay/android-developer/answer/9858738
- Understanding Google Play's Payments policy (FAQ: 1:1 services, consumption-only, loyalty and virtual currency): https://support.google.com/googleplay/android-developer/answer/10281818
- Changes to billing requirements for developers serving users in India: https://support.google.com/googleplay/android-developer/answer/13306652
- Understanding user choice billing: https://support.google.com/googleplay/android-developer/answer/13821247
- Enrol your app in alternative billing: https://support.google.com/googleplay/android-developer/answer/14245100
- Alternative billing APIs: https://developer.android.com/google/play/billing/alternative
- External transactions backend (reporting): https://developer.android.com/google/play/billing/outside-gpb-backend
- Service fees: https://support.google.com/googleplay/android-developer/answer/112622
- Tax (India section): https://support.google.com/googleplay/android-developer/answer/138000
- Billing choice programme (2026; India not listed): https://support.google.com/googleplay/android-developer/answer/17161464 and https://developer.android.com/google/play/billing/billingchoice
- External offers (EEA only): https://support.google.com/googleplay/android-developer/answer/14372887
- US external content links: https://support.google.com/googleplay/android-developer/answer/16470497
- Play Console (account, read 10 Dec): Home shows "Personal account"; Manage account → Alternative billing shows "You're not eligible to enrol at this time".

---

## 13. Unresolved questions

1. **Conversion loss** when purchase moves to the website. This decides C versus B; only a measured release answers it.
2. Whether Google treats **showing the Diamond balance and purchase history** in a consumption-only app as acceptable. Not addressed; low risk if no action is attached.
3. Whether **email or SMS** sent outside the app telling users to buy on the website is restricted for India. Not addressed on the pages read.
4. Whether the **4 % reduction** means percentage points (15 → 11) or a relative 4 %. Google's FAQ example shows 15 → 11; confirm on the invoice.
5. **GST:** rate on Diamond sales; whether Google's fee base excludes GST; GST on Google's fee and input credit; TCS on Play purchases. All for the CA.
6. **Razorpay contracted rates** for cards and UPI at scale. Production shows ₹0 on UPI so far.
7. **Organisation account timing** (D-U-N-S) and whether India enrolment then becomes eligible. Play Console currently says not eligible.
8. Whether Google would accept stranger social video chat as a **1:1 paid service**. Not recommended to test on the only developer account.
9. The website's **public domain** and whether its policy pages and checkout pass Razorpay's own website review.

---

**Single recommendation:** make Dashuri's Android app consumption-only and sell Diamonds on the Dashuri website through Razorpay, after the website checkout is live. Keep Play Billing and user choice billing ready but inactive, and switch to India user choice billing only if conversion data shows the saving is lost.
