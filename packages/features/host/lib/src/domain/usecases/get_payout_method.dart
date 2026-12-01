import 'package:dashuri_core/dashuri_core.dart';

import '../entities/payout_method.dart';
import '../repositories/payout_method_repository.dart';

/// GET /v1/host/payout-method (null: none added yet).
// Not final: application tests may mock use cases.
class GetPayoutMethod implements UseCase<PayoutMethod?, NoInput> {
  const GetPayoutMethod(this._repository);

  final PayoutMethodRepository _repository;

  @override
  Future<Result<PayoutMethod?>> call(NoInput input) => _repository.get();
}
