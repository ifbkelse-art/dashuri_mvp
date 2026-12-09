-- ₹1 live-test pack (40 Diamonds, same rate as the ₹99 pack). Lets the founder
-- run a real Razorpay payment whenever needed. Created hidden (10 Dec 2026:
-- hidden on prod after the live test); show it only for a test with:
--   update economy.diamond_packages set active = true where product_id = 'diamonds_40_test';
-- and hide it again afterwards (active = false). Idempotent.
insert into economy.diamond_packages (product_id, diamonds, active, sort_order, price_paise, label, badge, provisional)
values ('diamonds_40_test', 40, false, 7, 100, 'Test pack', null, false)
on conflict (product_id) do nothing;
