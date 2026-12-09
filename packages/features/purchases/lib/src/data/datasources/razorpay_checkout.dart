import 'dart:async';

import 'package:flutter/services.dart';
import 'package:razorpay_flutter/razorpay_flutter.dart';

import '../../domain/entities/checkout_outcome.dart';
import '../../domain/entities/gateway_order.dart';
import '../../domain/ports/payment_checkout.dart';

/// Razorpay Standard Checkout through `razorpay_flutter` (UPI intent, cards,
/// net banking and wallets in Razorpay's own UI).
///
/// The checkout receives only the PUBLIC key id and the server-created
/// provider order id; the amount is the order's, set by the server. The key
/// secret never reaches the app. Callbacks are hints: the caller always sends
/// the success values to the server, which verifies the signature and the
/// capture with Razorpay before any Diamonds are credited.
final class RazorpayCheckout implements PaymentCheckout {
  RazorpayCheckout({Razorpay Function()? factory, this.themeColor = '#B4234F'})
    : _factory = factory ?? Razorpay.new;

  final Razorpay Function() _factory;
  final String themeColor;

  @override
  Future<CheckoutOutcome> open(GatewayOrder order) async {
    if (order.keyId.isEmpty || order.providerOrderId.isEmpty) {
      return const CheckoutFailed('checkout_unavailable');
    }
    final completer = Completer<CheckoutOutcome>();
    final razorpay = _factory();
    void finish(CheckoutOutcome o) {
      if (!completer.isCompleted) completer.complete(o);
    }

    razorpay
      ..on(Razorpay.EVENT_PAYMENT_SUCCESS, (PaymentSuccessResponse r) {
        final paymentId = r.paymentId, signature = r.signature;
        if (paymentId == null || signature == null) {
          finish(const CheckoutFailed('checkout_incomplete'));
          return;
        }
        finish(
          CheckoutSucceeded(
            paymentId: paymentId,
            providerOrderId: r.orderId ?? order.providerOrderId,
            signature: signature,
          ),
        );
      })
      ..on(Razorpay.EVENT_PAYMENT_ERROR, (PaymentFailureResponse r) {
        finish(switch (r.code) {
          Razorpay.PAYMENT_CANCELLED => const CheckoutDismissed(),
          Razorpay.NETWORK_ERROR => CheckoutFailed(
            'network_unavailable',
            message: r.message,
          ),
          Razorpay.INVALID_OPTIONS || Razorpay.INCOMPATIBLE_PLUGIN =>
            CheckoutFailed('checkout_unavailable', message: r.message),
          _ => CheckoutFailed('payment_failed', message: r.message),
        });
      })
      // Wallet apps that finish outside the checkout: the server still
      // decides; the caller polls the order.
      ..on(Razorpay.EVENT_EXTERNAL_WALLET, (ExternalWalletResponse _) {
        finish(const CheckoutFailed('external_wallet'));
      });

    try {
      razorpay.open({
        'key': order.keyId,
        'order_id': order.providerOrderId,
        'amount': order.amountPaise,
        'currency': order.currency,
        'name': order.checkoutName,
        'description': order.description,
        'retry': {'enabled': true, 'max_count': 3},
        'timeout': 900,
        'theme': {'color': themeColor},
        // The buyer's verified number: Razorpay skips its contact screen.
        if (order.contact.isNotEmpty) 'prefill': {'contact': order.contact},
        'notes': {'dashuri_order_id': order.orderId},
      });
    } on PlatformException catch (e) {
      finish(CheckoutFailed('checkout_unavailable', message: e.message));
    } on MissingPluginException {
      finish(const CheckoutFailed('checkout_unavailable'));
    }
    try {
      return await completer.future;
    } finally {
      razorpay.clear();
    }
  }
}
