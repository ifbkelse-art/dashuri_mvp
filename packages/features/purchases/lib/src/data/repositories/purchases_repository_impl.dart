import 'package:dashuri_core/dashuri_core.dart';

import '../../domain/entities/checkout_outcome.dart';
import '../../domain/entities/gateway_order.dart';
import '../../domain/entities/package_catalogue.dart';
import '../../domain/entities/payment_rail.dart';
import '../../domain/entities/purchase_history_item.dart';
import '../../domain/entities/purchase_update.dart';
import '../../domain/entities/purchase_verification.dart';
import '../../domain/ports/payment_checkout.dart';
import '../../domain/repositories/purchases_repository.dart';
import '../datasources/purchases_remote_data_source.dart';
import '../datasources/store_billing.dart';

final class PurchasesRepositoryImpl implements PurchasesRepository {
  const PurchasesRepositoryImpl(
    this._remote,
    this._store,
    this._checkout, {
    required this.userChoiceBilling,
    this.razorpayDirectDemo = false,
    this.directCheckout = false,
  });

  /// Whether this build may offer direct Razorpay checkout (the server's
  /// `direct_checkout`, channel `web`) inside the app. OFF in staging and
  /// production builds: a Play-distributed app may sell Diamonds with
  /// Razorpay only through Google Play's user choice screen
  /// ([userChoiceBilling]). Audit P0-1, docs/audit/ARCHITECTURE_AUDIT_2026-12.md.
  final bool directCheckout;

  /// DEVELOPMENT DEMO ONLY: the demo billing stands in for Google Play, so
  /// the Play rail is treated as present even though the local server does
  /// not offer it. See DemoDirectRazorpayBilling.
  final bool razorpayDirectDemo;

  final PurchasesRemoteDataSource _remote;
  final StoreBilling _store;
  final PaymentCheckout _checkout;

  /// Build flag `DASHURI_USER_CHOICE_BILLING`: Razorpay is offered as Google
  /// Play's user choice alternative. Off until Play Console enrollment.
  final bool userChoiceBilling;

  @override
  Future<Result<PackageCatalogue>> loadPackages() async {
    final (catalogue, balance) = await (
      _remote.catalogue(),
      _remote.availableDiamonds(),
    ).wait;
    if (catalogue case Err(:final failure)) return Err(failure);
    final c = (catalogue as Success<PackageCatalogue>).value;
    var packages = c.packages;
    if (c.rails.contains(PaymentRail.googlePlay) &&
        await _store.isAvailable()) {
      final prices = await _store.queryPrices(
        packages.map((p) => p.productId).toSet(),
      );
      final map = prices.fold(
        onSuccess: (p) => p,
        onFailure: (_) => const <String, String>{},
      );
      packages = [for (final p in packages) p.withStorePrice(map[p.productId])];
    }
    return Success(
      PackageCatalogue(
        packages: packages,
        rails: razorpayDirectDemo
            ? {...c.rails, PaymentRail.googlePlay}
            : c.rails,
        approxPaisePerDiamondMilli: c.approxPaisePerDiamondMilli,
        directBonusBps: directCheckout ? c.directBonusBps : null,
        currentBalance: balance.fold(
          onSuccess: (b) => b,
          onFailure: (_) => null,
        ),
      ),
    );
  }

  @override
  Future<Set<PaymentRail>> clientRails() async {
    // Razorpay is reachable only through Google Play's choice screen, so it
    // needs Play Billing on the device too.
    if (!await _store.isAvailable()) return const {};
    return {
      PaymentRail.googlePlay,
      if (userChoiceBilling) PaymentRail.razorpay,
    };
  }

  @override
  Future<Result<void>> startPurchase(String productId) =>
      _store.launchPurchase(productId);

  @override
  Stream<PurchaseUpdate> purchaseUpdates() => _store.updates();

  @override
  Future<void> recoverUnfinished() => _store.recoverUnfinished();

  @override
  Future<Result<PurchaseVerification>> verify(
    PurchaseNeedsVerification purchase,
    IdempotencyKey key,
  ) {
    // Several screens each create a purchase handler and every one listens to
    // the store, so the same purchase token can arrive more than once at the
    // same moment. Share one in-flight request per token. The server also
    // deduplicates on the token, so this only avoids a pointless second call.
    final token = purchase.purchaseToken;
    final running = _verifying[token];
    if (running != null) return running;
    // A block body: `remove` returns this very future, and whenComplete waits
    // for a returned future, so an expression body would wait on itself.
    final future = _verifyOnce(purchase, key).whenComplete(() {
      _verifying.remove(token);
    });
    _verifying[token] = future;
    return future;
  }

  // Static because this class has a const constructor; tokens are unique, and
  // each entry is removed as soon as its request finishes.
  static final Map<String, Future<Result<PurchaseVerification>>> _verifying =
      {};

  Future<Result<PurchaseVerification>> _verifyOnce(
    PurchaseNeedsVerification purchase,
    IdempotencyKey key,
  ) async {
    final result = await _remote.verifyGooglePlay(purchase, key);
    if (result case Success(
      :final value,
    ) when value.status == 'credited' || value.status == 'rejected') {
      // Only now tell the store the purchase is finished.
      await _store.complete(purchase.purchaseToken);
    }
    return result;
  }

  @override
  Future<Result<GatewayOrder>> createOrder(
    String productId,
    IdempotencyKey key, {
    required String externalTransactionToken,
    required String billingState,
  }) => _remote.createOrder(
    productId,
    key,
    externalTransactionToken: externalTransactionToken,
    billingState: billingState,
  );

  @override
  Future<Result<GatewayOrder>> getOrder(String orderId) =>
      _remote.getOrder(orderId);

  @override
  Future<Result<GatewayOrder>> verifyPayment(
    String orderId,
    CheckoutSucceeded outcome,
    IdempotencyKey key,
  ) => _remote.verifyPayment(orderId, outcome, key);

  @override
  Future<CheckoutOutcome> openCheckout(GatewayOrder order) =>
      _checkout.open(order);

  @override
  Future<Result<({List<PurchaseHistoryItem> items, String? nextCursor})>>
  purchaseHistory({String? cursor}) => _remote.purchaseHistory(cursor: cursor);
}
