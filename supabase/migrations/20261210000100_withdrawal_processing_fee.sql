-- Host withdrawals: a processing fee comes out of each withdrawal (founder
-- decision 10 Dec 2026: 5%, set by PAYOUT_FEE_BPS; no PAN, no TDS). The host
-- is paid amount_paise - tds_paise - fee_paise. Existing rows keep fee 0.
alter table payouts.withdrawals
  add column if not exists fee_paise bigint not null default 0 check (fee_paise >= 0);
