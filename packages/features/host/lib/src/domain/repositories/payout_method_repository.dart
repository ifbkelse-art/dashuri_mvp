import 'package:dashuri_core/dashuri_core.dart';

import '../entities/payout_method.dart';

/// The host's payout method (GET / PUT /v1/host/payout-method).
abstract interface class PayoutMethodRepository {
  /// Null when the host has not added a payout method yet.
  Future<Result<PayoutMethod?>> get();

  /// Saves a UPI id; the name is reviewed by finance before the first payout.
  Future<Result<PayoutMethod?>> setUpi({
    required String holderName,
    required String vpa,
    required IdempotencyKey idempotencyKey,
  });

  /// Saves a bank account; the full number is never sent back.
  Future<Result<PayoutMethod?>> setBank({
    required String holderName,
    required String accountNumber,
    required String ifsc,
    required IdempotencyKey idempotencyKey,
  });
}
