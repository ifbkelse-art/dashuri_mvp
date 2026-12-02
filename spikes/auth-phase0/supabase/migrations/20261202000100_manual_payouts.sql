-- Manual host payouts (2 Dec 2026, founder decision): with
-- PAYOUT_PROVIDER=manual, finance pays approved withdrawals by UPI from the
-- business bank account and records the bank reference (UTR) in the finance
-- console. The attempt rows use provider 'manual' and the fund account id
-- 'upi:<vpa>' (UPI ids only; bank account numbers are never stored).
alter table payouts.payout_attempts drop constraint if exists payout_attempts_provider_check;
alter table payouts.payout_attempts
  add constraint payout_attempts_provider_check check (provider in ('razorpayx', 'manual'));
