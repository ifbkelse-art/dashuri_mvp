# Pricing: Dashuri Economy V2 (Level 1 video call, Google Play)

Written 10 Dec 2026 by /founder-pricing. Inputs: a 20-buyer simulated panel (`founder/panel/results.md`), the price curve (`founder/pricing-curve.md`), public competitor prices, and the CFO tool run at four prices. The buyers are simulated, so the panel picks what to test and proves nothing.

## 1. The price: keep Level 1 at 600 Diamonds a minute

**600 D/min costs ₹10.19 a minute** in the ₹499 pack. Across the packs it runs from ₹9.74 (₹4,999 pack) to ₹11.18 (₹19 pack).

| check | result |
| --- | --- |
| Panel's acceptable range | ₹2.05 to ₹12.00 a minute. ₹10.19 is **inside it, but near the top**. The median buyer starts to find it expensive at ₹8 and stops at ₹15. |
| Competitors (public price pages) | Dolly charges ₹12.73 to ₹37.50 a minute for video. Viaraa charges ₹12.00 to ₹20.57 a minute at its lowest host rate. Dashuri's Level 1 is **below every verified competitor price**. |
| Margin (CFO tool) | Each minute leaves **₹4.62 (45%)** after GST, the Play fee, host pay, video, checks and refunds. Break-even is **176 call-minutes a day** against about ₹24,300 a month of fixed costs. |

Why not cut it:
- The buyers who said no mostly said no because of **trust**: fake profiles, bots, stalling hosts, a scam in the past. The next biggest reason was having **no cheap way to try** it. Only 3 of 9 gave the price itself as the reason.
- Cutting the price everywhere gives up margin on every minute: 45% at ₹10.19, 41% at ₹6.03, 39% at ₹5.09. It also cuts host pay at the same rate, because host pay is set per Diamond.

Contribution per minute at each candidate price (CFO tool, `founder/numbers.json` at 600 D):

| Level 1 rate | ₹/min (₹499 pack) | contribution | margin | break-even minutes/day | host earns/min |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 600 D | ₹10.19 | ₹4.62 | 45.3% | 176 | ₹1.80 |
| 470 D | ₹7.98 | ₹3.47 | 43.5% | 234 | ₹1.41 |
| 355 D | ₹6.03 | ₹2.46 | 40.8% | 330 | ₹1.07 |
| 300 D | ₹5.09 | ₹1.97 | 38.7% | 412 | ₹0.90 |

Every candidate price stays above variable cost.

## 2. The ladder (already built)

The host levels L1 to L5 are the ladder: 600 / 900 / 1,200 / 1,800 / 2,400 D a minute. The reason to step up is a more experienced host. The panel only priced Level 1. Higher levels need their own test once there is real call data.

## 3. The opening offer: a cheap first call, with an end date

The panel's most repeated way to turn a no into a yes is **a free or ₹1 first minute, or a cheap first call**. 17 of the 20 "what would change my mind" answers name it, counted by reading each answer.

- The Free Call was removed on 3 Dec. This is a different offer: a **paid but discounted first call**, for example the first 3 minutes of a customer's first call at 300 D a minute.
- At 300 D that call still leaves ₹1.97 a minute, so it never sells below variable cost, and the host is still paid.
- It runs once per customer, until a stated date. No "was" price is shown, because no other price has been charged.
- One more finding: the ₹19 pack buys **1.7 minutes** at Level 1. Several buyers who bought it said they felt cheated after one short call. A first-purchase bonus on the ₹19 pack is the other option for this. It was in the original Economy V2 spec and was put on hold "for now".

## 4. What to test with real buyers

Play prices are the same for everyone and the level price is a single server rule. That leaves two ways to test:

1. **Change the opening offer, not the base price.** Run 2 weeks with no offer, then 2 weeks with the discounted first call. Measure the share of installs that buy, and the share of ₹19 buyers who buy a second time.
2. **If a base-price test is wanted:** compare Level 1 at 600 D and at 470 D (₹10.19 against ₹7.98) for 2 weeks each. Measure minutes per paying user and Dashuri's revenue per active user, not only the buy rate.

Better input: ask the closed testers the four price questions (too cheap, a bargain, getting expensive, too expensive) and run `van_westendorp.py` on their CSV. Real answers beat this panel.

## 5. The panel's top price objections (as written; simulated buyers, not testimonials)

1. "Ten to eleven rupees a minute just to talk, with nothing explicit, is more than my whole monthly data pack for a fifteen-minute chat." (P004)
2. "₹19 is under two minutes, and in the morning I'd feel like I'd been had." (P020)
3. "I already have diamonds and hosts I like on the app I use, and ₹10-11 a minute is about what I pay there, so there's nothing pulling me over." (P016)

The biggest objections that are not about price go to marketing and the offer:
- proof that hosts are real (show the Verified badge before a call);
- a neutral name on the Play receipt and the UPI entry;
- protection against hosts who stall or calls that drop.

## Limits

- **The panel is small and simulated.** It had 20 buyers, and every segment had 7 or fewer, so it is too thin to rank segments.
- **The 55% buy rate is an upper bound.** Language-model buyers tend to say yes, and almost every buyer only bought the ₹19 pack (1.5 purchases each in the first month).
- **Buyer names:** the panel tool gave some male buyers names from its own fixed list, some of them women's names. The answers stayed in character as men.
- **Competitor data:** Chamet's rates (1,200 to 6,000+ beans a minute) come only from third-party blogs and could not be checked. Manam Calling's ₹4 to ₹5 a minute plans do not say whether they cover video.
- **Fixed costs** are the base case of `docs/finance/DASHURI_FINANCIAL_ASSUMPTIONS.json`, not invoices. Sources are in `founder/cfo-sources.md`.

Sources:
- [Dolly pricing](https://dollyapp.in/pricing)
- [Viaraa](https://viaraa.in/tamil-video-call-app)
- [Manam Calling](https://manamcalling.com/)
- Chamet (third party): [talentzinagency.com](https://talentzinagency.com/become-chamet-host-streamer/), [lootbar.com](https://www.lootbar.com/blog/en/chamet-vs-bigo-live-which-platform-pays-hosts-more.html)

Next: `/founder-offer` to design the first-call offer and test it on a quick panel.
