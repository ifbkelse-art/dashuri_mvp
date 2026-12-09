import 'package:equatable/equatable.dart';

enum GatewayOrderState {
  created,
  credited,
  failed,
  expired;

  static GatewayOrderState fromWire(String value) => switch (value) {
    'credited' => credited,
    'failed' => failed,
    'expired' => expired,
    // 'created' and unknown future states: not final yet.
    _ => created,
  };

  bool get isFinal => this != created;
}

/// A checkout order created by the server (`POST /v1/purchases/orders`).
/// The amount comes from the server's package table, never from the app, and
/// the only key the app sees is the provider's PUBLIC key id.
final class GatewayOrder extends Equatable {
  const GatewayOrder({
    required this.orderId,
    required this.provider,
    required this.providerOrderId,
    required this.keyId,
    required this.productId,
    required this.amountPaise,
    required this.currency,
    required this.diamonds,
    required this.environment,
    required this.state,
    required this.diamondsCredited,
    this.checkoutName = 'Dashuri',
    this.description = '',
    this.contact = '',
  });

  /// Dashuri's order id (`dsh_…`), used for every server call.
  final String orderId;

  /// `razorpay`.
  final String provider;

  /// Provider order id handed to the checkout (`order_…`).
  final String providerOrderId;

  /// Public key id for the checkout (rzp_test_… / rzp_live_…).
  final String keyId;
  final String productId;
  final int amountPaise;
  final String currency;
  final int diamonds;

  /// `test` or `live`.
  final String environment;
  final GatewayOrderState state;

  /// Diamonds the server credited (0 until `credited`).
  final int diamondsCredited;
  final String checkoutName;
  final String description;

  /// The buyer's own phone (E.164) to prefill Razorpay; empty if unknown.
  final String contact;

  @override
  List<Object?> get props => [
    orderId,
    provider,
    providerOrderId,
    keyId,
    productId,
    amountPaise,
    currency,
    diamonds,
    environment,
    state,
    diamondsCredited,
    checkoutName,
    description,
    contact,
  ];
}
