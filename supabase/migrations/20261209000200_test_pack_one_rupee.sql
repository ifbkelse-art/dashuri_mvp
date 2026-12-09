-- ₹1 live-test pack (40 Diamonds, same rate as the ₹99 pack). Lets the founder
-- run a real Razorpay payment whenever needed. Hide with:
--   update economy.diamond_packages set active = false where product_id = 'diamonds_40_test';
-- Applied to dashuri-prod by hand on 9 Dec 2026; idempotent.
insert into economy.diamond_packages (product_id, diamonds, active, sort_order, price_paise, label, badge, provisional)
values ('diamonds_40_test', 40, true, 7, 100, 'Test pack', null, false)
on conflict (product_id) do nothing;
