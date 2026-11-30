import 'package:equatable/equatable.dart';

/// What the provider checkout reported. Never trusted for crediting: on
/// success the app sends these values to the server, which checks the
/// signature AND asks the provider whether the money was captured.
sealed class CheckoutOutcome extends Equatable {
  const CheckoutOutcome();

  @override
  List<Object?> get props => [];
}

/// The checkout's success callback (razorpay_payment_id, razorpay_order_id,
/// razorpay_signature).
final class CheckoutSucceeded extends CheckoutOutcome {
  const CheckoutSucceeded({
    required this.paymentId,
    required this.providerOrderId,
    required this.signature,
  });

  final String paymentId;
  final String providerOrderId;
  final String signature;

  @override
  List<Object?> get props => [paymentId, providerOrderId, signature];
}

/// The checkout reported an error (declined, network, invalid options…).
final class CheckoutFailed extends CheckoutOutcome {
  const CheckoutFailed(this.code, {this.message});

  final String code;
  final String? message;

  @override
  List<Object?> get props => [code, message];
}

/// The user closed the checkout before finishing.
final class CheckoutDismissed extends CheckoutOutcome {
  const CheckoutDismissed();
}
