# Dashuri: tax questions for the CA (host payouts and Diamond sales)

Prepared 10 Dec 2026 for BK Enterprises (proprietorship). Nothing here is tax
advice; it is the facts of the business and the questions we need answered
before host payouts are opened to the public. Please answer in writing so the
rates can be set in the app.

## 1. How the business works

- **Dashuri** is a mobile app where customers talk to **hosts** (independent
  individuals) by voice/video calls and chat.
- **Customers buy Diamonds** (in-app currency) with prices that include GST
  (for example ₹99 buys 4,000 Diamonds; packs run up to ₹5,999). Payment is by
  Google Play Billing, or by Razorpay (UPI, cards, net banking) with 10% bonus
  Diamonds. Razorpay is live; money settles to our SBI current account.
- **Calls and gifts spend Diamonds.** The host earns **Beans** from what the
  customer spends: 1 Diamond spent gives the host about 0.6 Beans, and
  200 Beans = ₹1 (by the app rules, rounded down). By that arithmetic, a ₹99
  pack (4,000 Diamonds) is worth about 2,399 Beans, about ₹12 to a host. The
  rest of the customer's money stays with Dashuri.
- **Hosts withdraw Beans** to their own UPI id or bank account. Minimum
  withdrawal ₹500; Beans are held for 7 days after a call. We pay by hand from
  the SBI current account and record the bank reference (UTR). The app
  currently deducts **no TDS** (`tds_paise = 0`).
- Hosts are individuals who sign up in the app; we collect their PAN only if
  we decide to (not collected today). Diamonds never expire.

## 2. Questions

### TDS on host payouts
1. Under which section should we deduct TDS when paying hosts: **194-O**
   (e-commerce operator paying a participant), **194J**, **194C**, **194R**, or
   none? Does Dashuri count as an "e-commerce operator"?
2. What **rate**, and is there a **threshold or exemption** for small
   individual hosts (for example the 194-O ₹5 lakh exemption with PAN)? What
   is the rate if the host gives no PAN (206AA)?
3. On what amount is TDS computed: the ₹ value of Beans withdrawn, or the
   customer's price of the Diamonds spent (gross, including GST)?
4. When is TDS deducted: at **credit** of Beans to the host, or at **payment**
   (withdrawal)? We pay in batches by UPI/NEFT.
5. Do we need a **TAN**, quarterly TDS returns (26Q) and Form 16A to each host?
6. Do we need to collect **PAN, address and a declaration** from every host
   before the first payout?

### GST
7. GST on Diamond sales: rate (18%?), is it a supply of services or a voucher
   or prepaid instrument, and **when is the supply taxed**: at sale of
   Diamonds or when consumed?
8. Is GST payable on the **platform's share** of each call, and does the
   **host's share** have its own GST treatment (hosts are small individuals;
   threshold ₹20 lakh)?
9. **TCS under section 52 of the CGST Act** (e-commerce operator): do we have
   to collect or file GSTR-8? At what rate?
10. For sales through **Google Play**, who is liable for GST on the Diamond
    sale, and what is our own tax treatment of Play's payouts (45-day
    settlement)? For the Razorpay channel the GST is ours.
11. **Invoices:** do we have to issue a tax invoice to each customer for a
    Diamond purchase (many are ₹99)?

### Books and other
12. **Razorpay fees and their GST** (input tax credit), and Google Play's
    15% / 30% service fee: how to book them.
13. **Refunds and chargebacks:** how to account for them and for any
    Diamonds already spent.
14. Is there anything else to do before paying hosts (for example **Form 15G/H
    not applicable**, **professional tax**, **foreign hosts**)?
15. **Alternative:** is it simpler to treat hosts as independent contractors
    and pay without a platform "commission" structure, and what would that
    change?

## 3. Numbers to give us (so the app can apply them)

| Item | Your answer |
|---|---|
| TDS section | |
| TDS rate (PAN given) | |
| TDS rate (no PAN) | |
| Threshold / exemption | |
| Deduct at credit or at payment | |
| GST rate on Diamond sales | |
| Collect PAN from hosts? | |
| GSTR-8 / TCS needed? | |

## 4. SBI current account limits (from public sources; confirm with SBI)

- **UPI:** ₹1,00,000 per day; 20 person-to-person payments per day (one source
  says 10). No separate higher current-account figure was found.
- **NEFT / RTGS:** free through net banking and mobile banking. RTGS is 24x7.
- **IMPS:** sources disagree (free up to ₹5 lakh versus ₹2 to ₹15 plus GST);
  check the tariff on the account.
- **Net banking third-party transfer limit:** default ₹10 lakh.
- These can change; please ask the branch for the written limits and charges on
  the current account.

## 5. What we do with your answers

The payout amount is `value of Beans withdrawn − TDS`. Once the section and rate
are fixed, we put them into the app's withdrawal calculation (`tds_paise`), show
TDS on each withdrawal in the console, and keep a TDS register for quarterly
returns. Payouts to the public stay off until then.
