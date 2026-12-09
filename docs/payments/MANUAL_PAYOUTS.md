# Manual host payouts (UPI or bank transfer from the SBI current account)

Founder decision, 2 Dec 2026: for the MVP, hosts are paid **by hand** from the
business current account (SBI) by **UPI**, and finance records each transfer
in the console. RazorpayX stays available for later (`PAYOUT_PROVIDER=razorpayx`).

## Switches

| Setting | Value |
|---|---|
| `PAYOUT_PROVIDER` | `manual` |
| `PAYOUT_DATA_KEY` | Secret Manager: base64 of 32 random bytes. Needed for bank accounts. Never change or lose it: saved accounts become unreadable |
| `PAYOUTS_ENABLED` | `true` to open withdrawals (founder decision 10 Dec 2026: no TDS, no PAN) |
| `PAYOUT_FEE_BPS` | processing fee per withdrawal in basis points; default `500` (5%), `0` turns it off |
| Migrations | `20261202000100_manual_payouts.sql` (lets attempts use provider `manual`), `20261210000100_withdrawal_processing_fee.sql` (`fee_paise`) |

No RazorpayX keys, fixed IP or monthly cost are needed.

## How it works

The normal payout flow is unchanged (ledger-backed, audited, one open
withdrawal per host, nobody acts on their own withdrawal); only the "send"
step is done by a person:

1. **Host adds a UPI id or a bank account with IFSC**
   (`PUT /v1/host/payout-method`, method `vpa` or `bank_account`). No identity
   check (founder, 7 Dec 2026); the host only has to be active. Bank details
   are stored AES-256-GCM encrypted with `PAYOUT_DATA_KEY`; without the key
   they are refused (`upi_only`). One destination cannot be used by two hosts
   (`payout_method_in_use`).
2. **Finance reviews the name** (Finance → Payout methods): enter the UPI
   id in your bank's UPI app and check the name it shows matches the host's
   profile name, then approve. (There is no automatic penny drop.)
3. **Host requests a withdrawal.** Beans move from available to reserved.
4. **Finance approves** the withdrawal. A payout attempt is created and waits
   in *queued*. The withdrawal page shows **Pay by UPI** with the amount and
   the exact UPI id (snapshotted at approval).
5. **Pay from SBI** by UPI (YONO Business / internet banking / UPI app on the
   current account). Check the payee name before confirming.
6. **Record it**: enter the bank's **UTR / transaction reference** and press
   **Mark paid**. The reserved Beans are settled in the ledger and the host
   sees the withdrawal as paid.
   - If the transfer failed: write why and press **Mark failed**. Then
     **Retry payout** (new attempt) or **Release Beans to host**.

Only mark paid **after** the money has left the account. A paid payout can't
be undone from the console (a bank reversal needs a fix by an engineer).

## API

| Endpoint | Body |
|---|---|
| `POST /v1/admin/finance/withdrawals/{id}/mark-paid` | `{utr, note?}`: UTR is 6–35 letters/digits |
| `POST /v1/admin/finance/withdrawals/{id}/mark-failed` | `{reason, note?}`: 3–300 characters |

Finance role, `Idempotency-Key` required, audited
(`payouts.manual_marked_paid` / `payouts.manual_marked_failed`). Code:
`backend/internal/adapters/manualpayout`, `backend/internal/modules/payouts/manual.go`.

## Before opening payouts to hosts

- **TDS / PAN**: founder decision 10 Dec 2026: none. Withdrawals carry
  `tds_paise = 0` and no PAN is collected; revisit at ITR filing.
- **Processing fee**: 5% (`PAYOUT_FEE_BPS=500`) comes out of each withdrawal.
  The host sees it before submitting; finance pays `amount - fee` (the
  attempt amount and the console's "net (pay this)").
- **Host app**: Earnings → Payout method lets the host add or change a UPI
  id (shown only when the build has `DASHURI_PAYOUTS_ENABLED`). Enable
  `PAYOUTS_ENABLED` (server) and `DASHURI_PAYOUTS_ENABLED` (app) together.
- **Bank limits and charges**: check SBI's UPI limit per transfer and per day
  on the current account, and any charges, for your weekly batch size.
- Keep the bank statement: reconcile each week's UTRs against it.
