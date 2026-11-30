# Reviewer guide: Dashuri web demo (30 Nov 2026)

**This is a demo build, and it says so on every screen.** It is the Dashuri web app running on sample data in your browser. It contacts no server and no payment provider, takes no real payment, and has no real accounts, hosts or calls. The real product is the Dashuri Android app (Google Play) on Dashuri's backend. Use this demo to see the screens, the customer journey and the policies. It is not evidence of live transaction volume.

## What Dashuri is
One-to-one video calls with hosts, for adults (18+) in India. Customers buy **Diamonds** (an in-app currency with no cash value) and spend them per minute of a connected call. Hosts earn **Beans** (see the Terms, Host Agreement and Billing & Refunds pages). Video calls and host mode are in the Android app and are not part of this demo.

## Where things are
- Public site and every policy: `/` (Terms, Privacy, Refunds, Cancellation, Shipping & Delivery, Community Guidelines, Child Safety, Grievance, Delete account, Contact, About, Pricing).
- The demo app: `/app/`. Reset it any time with "Reset demo" in the yellow banner.

## Walkthrough
1. `/app/` → enter any 10-digit number → code **123456** (demo only; the real app uses an SMS code).
2. First-run steps match the real app: confirm age (18+), name and gender, community rules.
3. **Discover**: sample hosts with rate per minute, Verified Host marks, search and filter. Open a host: bio, rate, Message, Report, Block. The video-call button is disabled because calls are Android-only.
4. **Messages**: start a chat from a host page and send messages.
5. **Buy Diamonds**: the same six packs and prices as the Pricing page. "Continue to demo checkout" opens a screen that stands in for PayU's hosted page. It is labelled as not PayU. You can simulate a successful payment, a failed payment, or cancel, to see each state.
6. **Wallet**: the Diamond balance and activity update only after a (simulated) successful payment.
7. **Profile**: edit profile, privacy and data choices, blocked people, data copy and account deletion requests, and every policy.

## What this demo does not show
Real PayU checkout, real balances or ledger, ID-checked hosts, video calls, host payouts. Those live in the production system. Do not treat this demo as a substitute for the production flow when assessing risk.
