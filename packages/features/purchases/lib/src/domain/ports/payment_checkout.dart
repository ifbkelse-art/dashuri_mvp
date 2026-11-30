import '../entities/checkout_outcome.dart';
import '../entities/gateway_order.dart';

/// Opens the provider checkout UI for a server-created order. Implemented
/// with `razorpay_flutter` in the data layer; faked in tests.
abstract interface class PaymentCheckout {
  Future<CheckoutOutcome> open(GatewayOrder order);
}
