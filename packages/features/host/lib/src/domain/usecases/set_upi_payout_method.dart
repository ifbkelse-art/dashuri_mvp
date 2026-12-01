import 'package:dashuri_core/dashuri_core.dart';

import '../entities/payout_method.dart';
import '../repositories/payout_method_repository.dart';

/// PUT /v1/host/payout-method with a UPI id.
// Not final: application tests may mock use cases.
class SetUpiPayoutMethod
    implements
        UseCase<
          PayoutMethod?,
          ({String holderName, String vpa, IdempotencyKey idempotencyKey})
        > {
  const SetUpiPayoutMethod(this._repository);

  final PayoutMethodRepository _repository;

  @override
  Future<Result<PayoutMethod?>> call(
    ({String holderName, String vpa, IdempotencyKey idempotencyKey}) input,
  ) => _repository.setUpi(
    holderName: input.holderName,
    vpa: input.vpa,
    idempotencyKey: input.idempotencyKey,
  );
}
