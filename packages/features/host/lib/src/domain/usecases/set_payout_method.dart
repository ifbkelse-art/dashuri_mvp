import 'package:dashuri_core/dashuri_core.dart';

import '../entities/payout_method.dart';
import '../repositories/payout_method_repository.dart';

/// PUT /v1/host/payout-method: a UPI id ([call]) or a bank account ([bank]).
// Not final: application tests may mock use cases.
class SetPayoutMethod
    implements
        UseCase<
          PayoutMethod?,
          ({String holderName, String vpa, IdempotencyKey idempotencyKey})
        > {
  const SetPayoutMethod(this._repository);

  final PayoutMethodRepository _repository;

  @override
  Future<Result<PayoutMethod?>> call(
    ({String holderName, String vpa, IdempotencyKey idempotencyKey}) input,
  ) => _repository.setUpi(
    holderName: input.holderName,
    vpa: input.vpa,
    idempotencyKey: input.idempotencyKey,
  );

  Future<Result<PayoutMethod?>> bank({
    required String holderName,
    required String accountNumber,
    required String ifsc,
    required IdempotencyKey idempotencyKey,
  }) => _repository.setBank(
    holderName: holderName,
    accountNumber: accountNumber,
    ifsc: ifsc,
    idempotencyKey: idempotencyKey,
  );
}
