import 'package:equatable/equatable.dart';

/// One purchase from `GET /v1/purchases/history`.
final class PurchaseHistoryItem extends Equatable {
  const PurchaseHistoryItem({
    required this.purchaseId,
    required this.productId,
    required this.diamonds,
    required this.rail,
    required this.state,
    required this.createdAt,
    this.pricePaise,
    this.orderId,
    this.refundState,
  });

  final String purchaseId;
  final String productId;
  final int diamonds;
  final int? pricePaise;

  /// `razorpay` (also historic `google_play` / `cashfree` rows).
  final String rail;

  /// `credited`, `reversed` (refunded / charged back), `pending`, `rejected`.
  final String state;
  final String? orderId;
  final DateTime createdAt;

  /// `none`, `partial` or `full` for gateway orders.
  final String? refundState;

  @override
  List<Object?> get props => [
    purchaseId,
    productId,
    diamonds,
    pricePaise,
    rail,
    state,
    orderId,
    createdAt,
    refundState,
  ];
}
