-- The withdrawal processing fee (5%) gets its own system ledger account, so a
-- paid withdrawal books "paid out" (what the bank sent the host) and "payout
-- fee" (what Dashuri kept) apart. Paid out then matches the bank statement.
insert into ledger.accounts (owner_user_id, kind, currency, non_negative)
values (null, 'sys_bean_payout_fee', 'BEAN', false)
on conflict (owner_user_id, kind) do nothing;
