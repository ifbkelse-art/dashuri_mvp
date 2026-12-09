/// Marks an order request as a direct Razorpay purchase (server channel
/// `web`): no Google Play token exists for it. The data layer turns this
/// into `{channel: web}`.
const directCheckoutToken = 'direct-razorpay-web';

/// Diamonds credited for [base] with a direct-checkout bonus of [bonusBps]
/// basis points (1000 = +10%); rounded down, as the server does.
int directDiamonds(int base, int bonusBps) => base + base * bonusBps ~/ 10000;
