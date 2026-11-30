import 'package:dashuri_core/dashuri_core.dart';

import '../entities/purchase_history_item.dart';
import '../repositories/purchases_repository.dart';

/// GET /v1/purchases/history (own purchases, newest first).
// Not final: application tests mock use cases.
class LoadPurchaseHistory
    implements
        UseCase<
          ({List<PurchaseHistoryItem> items, String? nextCursor}),
          String?
        > {
  const LoadPurchaseHistory(this._repository);

  final PurchasesRepository _repository;

  @override
  Future<Result<({List<PurchaseHistoryItem> items, String? nextCursor})>> call(
    String? cursor,
  ) => _repository.purchaseHistory(cursor: cursor);
}
