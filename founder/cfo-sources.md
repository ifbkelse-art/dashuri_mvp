# Sources for founder/numbers.json (Level 1 call-minute, Google Play)

- Price: 600 Diamonds a minute (Economy V2 level price, migration 20261210000300). The ₹499 Play pack gives 29,395 Diamonds, so 600 D = ₹10.19.
- GST: 18% included in the Play price (finance model gstRate).
- Google Play fee: 15% of the price net of GST (finance model base: playFee 0.15, playFeeOnGross 0).
- Host pay: 0.6 Beans per Diamond, 200 Beans = ₹1 (Economy V2), so 600 D pays ₹1.80.
- Video plus nudity checks: ₹0.67 a minute (docs/business-model-report.md unit table: Stream about ₹0.27, Sightengine about ₹0.40).
- Refunds plus chargebacks: 2.5% of the price (finance model base: refunds 1.5% plus chargebacks 1%).
- Fixed monthly: base case of docs/finance/DASHURI_FINANCIAL_ASSUMPTIONS.json. These are estimates, not invoices. Cloud costs are converted at ₹89 = $1.
- Startup: left empty. The app is already built, so that spend is sunk.
- Volume: plan and capacity are both set to 810 minutes a day. That is 15 hosts × 60% of days online × 2.5 h × 60 min × 60% busy, from the finance model base. It is a capacity estimate, not a forecast, so the tool's year-1 figures should not be used.
