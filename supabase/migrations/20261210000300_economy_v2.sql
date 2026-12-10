-- Economy V2 (founder decision, 10 Dec 2026).
--
--   * 1 Diamond spent = 0.6 Beans; 200 Beans = ₹1 (unchanged).
--   * Base price 63 Diamonds = ₹1 paying Razorpay directly, with a pack
--     bonus from 0% to 15%. Google Play packs give 85% of that (Google's fee).
--   * The host's level sets the call price: L1 600, L2 900, L3 1,200,
--     L4 1,800, L5 and above 2,400 Diamonds/minute. Hosts no longer choose.
--   * Gifts cost 10 to 30,000 Diamonds.
--   * Every Diamond amount is a multiple of 5, so Beans are always whole.
--
-- The rule set row must exist before the API that posts with it is deployed
-- (ledger.journal_entries.rule_set_version references it). Idempotent.

-- ---------------------------------------------------------------- rule set
insert into economy.rule_sets (version, rules, effective_from) values (
  '2026-12-10-economy-v2',
  jsonb_build_object(
    'beans_per_diamonds', jsonb_build_object('beans', 3, 'diamonds', 5),
    'paise_per_bean', jsonb_build_object('numerator', 1, 'denominator', 2),
    'level_prices', jsonb_build_array(600, 900, 1200, 1800, 2400),
    'price_step', 5, 'max_host_share_bps', 3600,
    'diamonds_per_rupee', jsonb_build_object('razorpay', 63, 'google_play_percent_of_razorpay', 85),
    'xp', jsonb_build_object('diamond_weight', 8, 'bean_weight', 1,
            'thresholds', jsonb_build_array(0,32000,100000,250000,600000,1500000,3500000,8000000,18000000,40000000),
            'thresholds_status', 'proposal_unresolved'),
    'bean_hold_days', 7, 'min_withdrawal_paise', 50000, 'withdrawal_fee_bps', 500,
    'promo_diamond_ttl_days', 30, 'min_start_balance_seconds', 60, 'low_balance_warning_seconds', 30,
    'interruption_threshold_seconds', 10, 'spend_order', 'promotional_first'
  ),
  '2026-12-10T00:00:00Z'
) on conflict (version) do nothing;

-- ---------------------------------------------------------------- packs
-- diamonds: what a Google Play purchase credits. direct_diamonds: what paying
-- Razorpay directly credits (it replaces RAZORPAY_DIRECT_BONUS_BPS).
alter table economy.diamond_packages add column if not exists direct_diamonds bigint;
update economy.diamond_packages set direct_diamonds = diamonds where direct_diamonds is null;
alter table economy.diamond_packages alter column direct_diamonds set not null;
do $$
begin
  if not exists (select 1 from pg_constraint where conname = 'diamond_packages_direct_diamonds_positive') then
    alter table economy.diamond_packages
      add constraint diamond_packages_direct_diamonds_positive check (direct_diamonds > 0),
      add constraint diamond_packages_diamonds_step check (diamonds % 5 = 0),
      add constraint diamond_packages_direct_diamonds_step check (direct_diamonds % 5 = 0);
  end if;
end $$;

-- The old packs stop selling (orders keep referencing them).
update economy.diamond_packages set active = false
 where product_id in ('diamonds_4000','diamonds_12500','diamonds_26000','diamonds_54000','diamonds_140000','diamonds_290000');

insert into economy.diamond_packages (product_id, diamonds, direct_diamonds, active, sort_order, price_paise, label, badge, provisional) values
  ('diamonds_1020',     1020,   1200, true, 1,   1900, 'Mini',    null,           false),
  ('diamonds_2680',     2680,   3150, true, 2,   4900, 'Starter', null,           false),
  ('diamonds_5570',     5570,   6550, true, 3,   9900, 'Small',   null,           false),
  ('diamonds_14400',   14400,  16940, true, 4,  24900, 'Medium',  null,           false),
  ('diamonds_29395',   29395,  34580, true, 5,  49900, 'Popular', 'Most popular', false),
  ('diamonds_59915',   59915,  70490, true, 6,  99900, 'Large',   null,           false),
  ('diamonds_152560', 152560, 179480, true, 7, 249900, 'Premium', null,           false),
  ('diamonds_307855', 307855, 362180, true, 8, 499900, 'Mega',    'Best value',   false)
on conflict (product_id) do nothing;
update economy.diamond_packages set sort_order = 9 where product_id = 'diamonds_40_test';

-- ---------------------------------------------------------------- gifts
-- Same ten gifts, new prices; every change is recorded in price_changes.
with v(id, price) as (values
  ('rose', 10), ('teddy', 50), ('watch', 100), ('gold_ring', 200), ('diamond_ring', 500),
  ('luxury_gift', 1000), ('royal_gift', 2000), ('premium_gift', 5000), ('super_gift', 10000), ('elite_gift', 30000)
), old as (
  select id, diamond_price from gifts.catalogue
), changed as (
  update gifts.catalogue c set diamond_price = v.price
    from v
   where c.id = v.id and c.diamond_price <> v.price
  returning c.id, v.price
)
insert into gifts.price_changes (gift_id, old_price, new_price, changed_by, reason)
select c.id, o.diamond_price, c.price, 'system:migration', 'Economy V2 (founder, 10 Dec 2026)'
  from changed c join old o using (id);

do $$
begin
  if not exists (select 1 from pg_constraint where conname = 'catalogue_diamond_price_step') then
    alter table gifts.catalogue add constraint catalogue_diamond_price_step check (diamond_price % 5 = 0);
  end if;
end $$;

-- ---------------------------------------------------------------- host prices
-- The level sets the price. Stored rates move to the level price now; the API
-- keeps them in step afterwards (call start, the sync-host-prices job).
with lv as (
  select h.user_id, h.rate_per_minute as old_rate,
         (array[600, 900, 1200, 1800, 2400]::bigint[])[least(5, (
           select count(*) from unnest(array[0,32000,100000,250000,600000,1500000,3500000,8000000,18000000,40000000]::bigint[]) t
            where t <= coalesce((select ux.lifetime_xp from ledger.user_xp ux where ux.user_id = h.user_id), 0)))::int] as price
    from hosting.hosts h
), changed as (
  update hosting.hosts h set rate_per_minute = lv.price
    from lv where lv.user_id = h.user_id and h.rate_per_minute <> lv.price
  returning h.user_id, lv.old_rate, lv.price
)
insert into audit.events (actor, action, target, details)
select 'system:migration', 'host.rate_set_by_level', user_id::text,
       jsonb_build_object('from', old_rate, 'to', price, 'reason', 'economy_v2')
  from changed;
