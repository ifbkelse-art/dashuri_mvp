# Reference log: a competitor's host withdrawal flow (screen recording)

Logged 10 Dec 2026 from a YouTube screen recording titled "Metwallet/Chamet/Chillchat
Withdrawal Step by Step Full Video In Detail" (4 min 4 s, 17 screenshots shared by the
founder). This is an observation log only: no decisions, no code changes. Personal
details visible in the recording (emails, names, birthday, address) are not copied here.

## Flow, in order

1. **Host app "My Beans" screen (ChillChat).**
   - Beans balance with a currency equivalent underneath: 46,223 Beans = $4.62
     (so 10,000 Beans = $1).
   - A separate "Withdrawable Money" card ($13.9) with a **Withdraw** button, apart
     from the Beans balance.
   - Monthly Earnings: month picker, a category filter ("All") and a daily line chart
     with a tooltip. Icons at the top for history and for support.
2. **Withdraw screen: "Complete the conditions to withdraw".** A checklist with a tick
   or cross for each requirement: Gmail (verified, masked), Face verification
   (verified), MetWallet (not yet linked).
3. **Tap MetWallet** gives a confirm popup: MetWallet is the official withdrawal
   platform; make sure the account belongs to yourself. Single **Confirm** button.
4. **Redirect to MetWallet**, a separate wallet app: Welcome screen with **Email** or
   **Phone** (a "Last Login" tag on the previous method), user agreement and privacy
   checkbox, language picker.
5. **Sign-up by email:** enter email, then a 6-digit code (a "Wrong code" toast shows on a
   bad code, "Resend" link), then choose **country** (warning: cannot be modified after
   registration) and set a password twice.
6. **Authorize screen:** the host app asks to read nickname, avatar and gender from the
   wallet account, with an "Enable Quick Login" tick and **Authorize** / **Switch
   Account** buttons.
7. **Tiered verification inside the wallet** (each tier raises the daily withdrawal limit):

   | Tier | What the host gives | Daily limit |
   |---|---|---|
   | Basic Level | first, middle, last name, gender, birthday, email, address | $50 |
   | Semi-Verified | photo ID upload | $5,000 |
   | Fully-Verified | not shown in the recording | $10,000 |

   Screens show a progress header (Basic / Semi / Fully, each "Completed" or "To be
   filled in"), **Continue filling in** and **Submit information** buttons. The
   wallet's home shows the three limits as a ladder with a **Modify My Info** button.
   **Cash Out** stays greyed out until the account is verified.
8. **Withdrawing from the host app:** enter an amount ($10 in the demo), "Withdrawable
   $3.9 / All" shortcut, a **Withdraw** button, then a "Withdrawal successful" dialog
   with **Got it** / **Go to MetWallet**, plus an in-app "System Message: Withdrawal
   successful, click to view" notification.
9. **Money arrives in the wallet** as a transaction row, "Chamet User Salary ID:…",
   +$10 with a GMT timestamp. Filter chips: All, Chamet salary, User salary, and more.
10. **Wallet Cash Out:** "Linked Withdrawal Account" lists **Bank Card, PayPal, EPay,
    USDT (TRC-20)**, each with a **Bind** button. The Cash Out screen shows: Transfer
    to (method, masked account), Transfer amount, Withdrawable balance with an "All"
    shortcut, **Fee $0.30** on $10 (3%), a red rule "The cash out amount must be
    ≥ $10.00", and **Submit**.

## Facts to remember (as observed)

- Two-step money path: host app Beans become money in a **separate wallet app**, then a
  second withdrawal from that wallet to a bank or crypto account.
- Withdrawal limits rise with identity checks in tiers ($50, $5,000, $10,000 a day).
- The fee and the minimum are shown on the cash-out screen before submitting.
- A visible requirements checklist gates withdrawal (email, face check, wallet link).
- The recording is in US dollars; none of it is specific to India (no UPI, no TDS).

## Addendum: the last minute of the recording (4 more screenshots, 3:17 to 3:32)

11. **Payment password.** After Submit, a bottom sheet "Please enter the payment
    password" with a 6-box PIN field and an in-app numeric keypad (a keyboard-switch key
    and a close button). A separate wallet payment PIN, not the login password.
12. **Completion screen.** Green tick, "Completed. Estimated arrival time: within 7
    working days", and a **Back** button.
13. **Wallet history after cash-out.** Balance back to $0.00. Two new rows with the same
    timestamp: "Epay withdrawal fee -$0.3" and "Epay withdrawal -$9.7". The fee is a
    separate ledger line from the payout.
14. **Transaction Detail screen.** -$9.7, status Completed, "Epay withdrawal", then a table:
    creation date, last status date, requested amount $9.70, amount to pay $10.00,
    processing fee $0.30, then country, name, method, masked account.

## Extra facts to remember

- The fee is taken out of the $10: the user receives $9.70 and the fee is its own
  ledger row.
- Arrival is stated up front as "within 7 working days" on the completion screen.
- A payment PIN gates each cash-out, on top of login.
- The detail screen shows requested amount, amount to pay and fee separately.
- The end of the video overlays a third-party agency's name and phone number (an
  advert on the recording, not part of the app). Not copied here.
