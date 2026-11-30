import 'package:feature_purchases/feature_purchases.dart';

const popular = DiamondPackage(
  productId: 'dia_1199',
  diamonds: 54000,
  pricePaise: 119900,
  label: 'Popular',
  badge: 'Most popular',
  provisional: true,
);
const starter = DiamondPackage(
  productId: 'dia_99',
  diamonds: 4000,
  pricePaise: 9900,
  label: 'Starter',
  provisional: true,
);

/// Google Play Billing + Razorpay as Play's user choice alternative.
const bothRails = {PaymentRail.googlePlay, PaymentRail.razorpay};

PackageCatalogue catalogue({Set<PaymentRail> rails = bothRails}) =>
    PackageCatalogue(
      packages: const [starter, popular],
      rails: rails,
      currentBalance: 12480,
    );

GatewayOrder order({
  GatewayOrderState state = GatewayOrderState.created,
  int credited = 0,
}) => GatewayOrder(
  orderId: 'dsh_1',
  provider: 'razorpay',
  providerOrderId: 'order_1',
  keyId: 'rzp_test_k',
  productId: 'dia_1199',
  amountPaise: 119900,
  currency: 'INR',
  diamonds: 54000,
  environment: 'test',
  state: state,
  diamondsCredited: credited,
);

const success = CheckoutSucceeded(
  paymentId: 'pay_1',
  providerOrderId: 'order_1',
  signature: 'sig',
);

const alternative = PurchaseAlternativeBillingChosen(
  'dia_1199',
  externalTransactionToken: 'ext-tok-1',
);
