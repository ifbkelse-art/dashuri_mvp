import '../entities/checkout_outcome.dart';
import '../entities/gateway_order.dart';

/// Opens the provider checkout UI for a server-created order. The Android
/// app has no direct checkout ([NoPaymentCheckout]); faked in tests.
abstract interface class PaymentCheckout {
  Future<CheckoutOutcome> open(GatewayOrder order);
}
