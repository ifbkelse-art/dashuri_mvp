import 'package:dashuri_core/dashuri_core.dart';

import '../entities/checkout_outcome.dart';
import '../entities/gateway_order.dart';
import '../entities/package_catalogue.dart';
import '../entities/payment_rail.dart';
import '../entities/purchase_history_item.dart';
import '../entities/purchase_update.dart';
import '../entities/purchase_verification.dart';

abstract interface class PurchasesRepository {
  /// Server catalogue (prices, rails) merged with Play product details.
  Future<Result<PackageCatalogue>> loadPackages();

  /// Rails this build and device support: Google Play when running on
  /// Android with Play Billing available; Razorpay (as Play's user choice
  /// alternative) only when the build enables user choice billing.
  Future<Set<PaymentRail>> clientRails();

  /// Opens the Play purchase flow. With user choice billing on, Google Play
  /// first shows its choice screen. The outcome arrives on [purchaseUpdates].
  Future<Result<void>> startPurchase(String productId);

  /// Every purchase event from Play, including ones from previous sessions
  /// that were never verified, and user-choice selections.
  Stream<PurchaseUpdate> purchaseUpdates();

  /// Asks the store to re-deliver unfinished purchases on [purchaseUpdates].
  Future<void> recoverUnfinished();

  /// Sends the token to the server, which verifies it with Google and credits
  /// the ledger. On `credited` or `rejected` the repository completes the
  /// purchase with Play; on `pending` it does not.
  Future<Result<PurchaseVerification>> verify(
    PurchaseNeedsVerification purchase,
    IdempotencyKey key,
  );

  /// POST /v1/purchases/orders for the user-choice alternative (Razorpay).
  Future<Result<GatewayOrder>> createOrder(
    String productId,
    IdempotencyKey key, {
    required String externalTransactionToken,
    required String billingState,
  });

  /// GET /v1/purchases/orders/{orderId}
  Future<Result<GatewayOrder>> getOrder(String orderId);

  /// POST /v1/purchases/orders/{orderId}/verify
  Future<Result<GatewayOrder>> verifyPayment(
    String orderId,
    CheckoutSucceeded outcome,
    IdempotencyKey key,
  );

  /// Opens the Razorpay checkout UI.
  Future<CheckoutOutcome> openCheckout(GatewayOrder order);

  /// GET /v1/purchases/history
  Future<Result<({List<PurchaseHistoryItem> items, String? nextCursor})>>
  purchaseHistory({String? cursor});
}
