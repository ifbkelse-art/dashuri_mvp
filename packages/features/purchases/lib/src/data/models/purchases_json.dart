import 'package:dashuri_network/dashuri_network.dart';

import '../../domain/entities/diamond_package.dart';
import '../../domain/entities/gateway_order.dart';
import '../../domain/entities/package_catalogue.dart';
import '../../domain/entities/payment_rail.dart';
import '../../domain/entities/purchase_history_item.dart';
import '../../domain/entities/purchase_verification.dart';

/// `DiamondPackageItem`: `{product_id, diamonds, direct_diamonds, price_paise,
/// label, badge, provisional}`.
DiamondPackage diamondPackageFromJson(JsonMap json) => DiamondPackage(
  productId: json['product_id']! as String,
  diamonds: (json['diamonds']! as num).toInt(),
  directDiamonds: (json['direct_diamonds'] as num?)?.toInt(),
  pricePaise: (json['price_paise'] as num?)?.toInt(),
  label: json['label'] as String?,
  badge: json['badge'] as String?,
  provisional: json['provisional'] == true,
);

/// `DiamondPackageList` with `rails` and the ₹-estimate basis. Unknown rails
/// (e.g. the legacy `cashfree`) are ignored; older servers without `rails`
/// mean Google Play only.
PackageCatalogue packageCatalogueFromJson(JsonMap json) {
  final rails = json['rails'];
  return PackageCatalogue(
    packages: (json['items']! as List<Object?>)
        .cast<JsonMap>()
        .map(diamondPackageFromJson)
        .toList(),
    rails: rails is List<Object?>
        ? rails.whereType<String>().map(PaymentRail.fromWire).nonNulls.toSet()
        : const {PaymentRail.googlePlay},
    approxPaisePerDiamondMilli: (json['approx_paise_per_diamond_milli'] as num?)
        ?.toInt(),
    directBonusBps: json['direct_checkout'] is Map<String, Object?>
        ? ((json['direct_checkout']! as Map<String, Object?>)['bonus_bps']
                  as num?)
              ?.toInt()
        : null,
  );
}

/// `GatewayOrder` from `POST /v1/purchases/orders` and friends.
GatewayOrder gatewayOrderFromJson(JsonMap json) => GatewayOrder(
  orderId: json['order_id']! as String,
  provider: json['provider'] as String? ?? 'razorpay',
  providerOrderId: json['provider_order_id'] as String? ?? '',
  keyId: json['key_id'] as String? ?? '',
  productId: json['product_id']! as String,
  amountPaise: (json['amount_paise']! as num).toInt(),
  currency: json['currency'] as String? ?? 'INR',
  diamonds: (json['diamonds']! as num).toInt(),
  environment: json['environment'] as String? ?? 'test',
  state: GatewayOrderState.fromWire(json['state']! as String),
  diamondsCredited: (json['diamonds_credited'] as num?)?.toInt() ?? 0,
  checkoutName: json['checkout_name'] as String? ?? 'Dashuri',
  description: json['description'] as String? ?? '',
  contact: json['contact'] as String? ?? '',
);

PurchaseHistoryItem purchaseHistoryItemFromJson(JsonMap json) =>
    PurchaseHistoryItem(
      purchaseId: json['purchase_id']! as String,
      productId: json['product_id']! as String,
      diamonds: (json['diamonds']! as num).toInt(),
      pricePaise: (json['price_paise'] as num?)?.toInt(),
      rail: json['rail']! as String,
      state: json['state']! as String,
      orderId: json['order_id'] as String?,
      createdAt: DateTime.parse(json['created_at']! as String),
      refundState: json['refund_state'] as String?,
    );

PurchaseVerification purchaseVerificationFromJson(JsonMap json) =>
    PurchaseVerification(
      purchaseId: json['purchase_id']! as String,
      status: json['status']! as String,
      diamondsCredited: (json['diamonds_credited']! as num).toInt(),
    );
