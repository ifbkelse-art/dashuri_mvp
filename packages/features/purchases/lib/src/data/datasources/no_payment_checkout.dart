import '../../domain/entities/checkout_outcome.dart';
import '../../domain/entities/gateway_order.dart';
import '../../domain/ports/payment_checkout.dart';

/// The Android app sells Diamonds only through Google Play Billing (founder
/// decision, 10 Dec 2026). The Razorpay SDK was removed from the app on
/// 12 Dec 2026 (Play Console flagged its deprecated window APIs); direct
/// Razorpay payments stay on the website. Any path that would open a direct
/// checkout gets a clean "unavailable" instead.
final class NoPaymentCheckout implements PaymentCheckout {
  const NoPaymentCheckout();

  @override
  Future<CheckoutOutcome> open(GatewayOrder order) async =>
      const CheckoutFailed('checkout_unavailable');
}
