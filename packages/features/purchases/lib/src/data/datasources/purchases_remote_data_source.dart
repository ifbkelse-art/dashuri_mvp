import 'package:dashuri_core/dashuri_core.dart';
import 'package:dashuri_network/dashuri_network.dart';

import '../../domain/entities/checkout_outcome.dart';
import '../../domain/entities/direct_checkout.dart';
import '../../domain/entities/gateway_order.dart';
import '../../domain/entities/package_catalogue.dart';
import '../../domain/entities/purchase_history_item.dart';
import '../../domain/entities/purchase_update.dart';
import '../../domain/entities/purchase_verification.dart';
import '../models/purchases_json.dart';
import 'demo_direct_razorpay_billing.dart';

// Not final: repository tests mock it.
class PurchasesRemoteDataSource {
  const PurchasesRemoteDataSource(this._api);

  final ApiClient _api;

  Future<Result<PackageCatalogue>> catalogue() => _api.get(
    '/v1/purchases/packages',
    // Same list for everyone; changes rarely. A purchase drops it.
    cacheFor: const Duration(minutes: 30),
    decode: objectDecoder(packageCatalogueFromJson),
  );

  /// Available Diamonds for the "Current balance" row (W02).
  Future<Result<int>> availableDiamonds() => _api.get(
    '/v1/wallet',
    decode: objectDecoder((j) => (j['available_diamonds']! as num).toInt()),
  );

  Future<Result<PurchaseVerification>> verifyGooglePlay(
    PurchaseNeedsVerification p,
    IdempotencyKey key,
  ) => _api.post(
    '/v1/purchases/google-play',
    decode: objectDecoder(purchaseVerificationFromJson),
    body: {
      'product_id': p.productId,
      'purchase_token': p.purchaseToken,
      if (p.orderId != null) 'order_id': p.orderId,
    },
    idempotencyKey: key,
  );

  /// The user-choice alternative: the order carries Google Play's
  /// external transaction token and the buyer's state for Google's report.
  Future<Result<GatewayOrder>> createOrder(
    String productId,
    IdempotencyKey key, {
    required String externalTransactionToken,
    required String billingState,
  }) => _api.post(
    '/v1/purchases/orders',
    decode: objectDecoder(gatewayOrderFromJson),
    body:
        externalTransactionToken == DemoDirectRazorpayBilling.demoToken ||
            externalTransactionToken == directCheckoutToken
        // Development demo only: no Google token exists; the local demo
        // server accepts the `web` channel (RAZORPAY_WEB_CHECKOUT_ENABLED).
        ? {'product_id': productId, 'channel': 'web'}
        : {
            'product_id': productId,
            'channel': 'play_user_choice',
            'external_transaction_token': externalTransactionToken,
            'billing_state': billingState,
          },
    idempotencyKey: key,
  );

  Future<Result<GatewayOrder>> getOrder(String orderId) => _api.get(
    '/v1/purchases/orders/${Uri.encodeComponent(orderId)}',
    decode: objectDecoder(gatewayOrderFromJson),
  );

  Future<Result<GatewayOrder>> verifyPayment(
    String orderId,
    CheckoutSucceeded outcome,
    IdempotencyKey key,
  ) => _api.post(
    '/v1/purchases/orders/${Uri.encodeComponent(orderId)}/verify',
    decode: objectDecoder(gatewayOrderFromJson),
    body: {
      'provider_order_id': outcome.providerOrderId,
      'provider_payment_id': outcome.paymentId,
      'provider_signature': outcome.signature,
    },
    idempotencyKey: key,
  );

  Future<Result<({List<PurchaseHistoryItem> items, String? nextCursor})>>
  purchaseHistory({String? cursor}) => _api.get(
    '/v1/purchases/history?limit=30${cursor == null ? '' : '&cursor=${Uri.encodeComponent(cursor)}'}',
    decode: objectDecoder(
      (j) => (
        items: (j['items']! as List<Object?>)
            .cast<JsonMap>()
            .map(purchaseHistoryItemFromJson)
            .toList(),
        nextCursor: j['next_cursor'] as String?,
      ),
    ),
  );
}
