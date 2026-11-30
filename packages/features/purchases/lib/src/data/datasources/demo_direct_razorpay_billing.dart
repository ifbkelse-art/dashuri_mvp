import 'dart:async';

import 'package:dashuri_core/dashuri_core.dart';

import '../../domain/entities/purchase_update.dart';
import 'store_billing.dart';

/// DEVELOPMENT DEMO ONLY (`DASHURI_RAZORPAY_DIRECT_DEMO`, honoured only when
/// `DASHURI_ENV=development`).
///
/// Stands in for Google Play so the real in-app Razorpay flow (state picker →
/// native Razorpay checkout → server verification) can be tried before Play's
/// user choice billing enrollment. Pressing Buy behaves as if the user had
/// picked "Razorpay" on Google's choice screen. Orders are created with the
/// `web` channel (no Google token), which the server accepts only when
/// `RAZORPAY_WEB_CHECKOUT_ENABLED` is set — i.e. a local demo server.
///
/// Never enable in staging/production: Diamonds sold this way are not
/// reported to Google Play.
final class DemoDirectRazorpayBilling implements StoreBilling {
  static const demoToken = 'demo-direct-razorpay';

  final _updates = StreamController<PurchaseUpdate>.broadcast();

  @override
  Future<bool> isAvailable() async => true;

  @override
  Future<Result<Map<String, String>>> queryPrices(
    Set<String> productIds,
  ) async => const Success(<String, String>{});

  @override
  Future<Result<void>> launchPurchase(String productId) async {
    scheduleMicrotask(
      () => _updates.add(
        PurchaseAlternativeBillingChosen(
          productId,
          externalTransactionToken: demoToken,
        ),
      ),
    );
    return const Success(null);
  }

  @override
  Stream<PurchaseUpdate> updates() => _updates.stream;

  @override
  Future<void> recoverUnfinished() async {}

  @override
  Future<Result<void>> complete(String purchaseToken) async =>
      const Success(null);
}
