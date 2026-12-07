import 'package:dashuri_core/dashuri_core.dart';
import 'package:dashuri_network/dashuri_network.dart';

import '../../domain/entities/payout_method.dart';
import '../../domain/repositories/payout_method_repository.dart';

/// GET / PUT /v1/host/payout-method. The server never echoes a full UPI id
/// or account number back.
class HostPayoutMethodRemoteDataSource implements PayoutMethodRepository {
  const HostPayoutMethodRemoteDataSource(this._api);

  final ApiClient _api;

  /// Null when the host has not added a payout method yet (404).
  @override
  Future<Result<PayoutMethod?>> get() async {
    final r = await _api.get<PayoutMethod?>(
      '/v1/host/payout-method',
      decode: (json) => payoutMethodFromJson(json! as Map<String, Object?>),
    );
    return switch (r) {
      Err(failure: NotFoundFailure()) => const Success(null),
      _ => r,
    };
  }

  /// Saves a UPI id. The name is reviewed by finance before the first payout.
  @override
  Future<Result<PayoutMethod?>> setUpi({
    required String holderName,
    required String vpa,
    required IdempotencyKey idempotencyKey,
  }) => _api.put<PayoutMethod?>(
    '/v1/host/payout-method',
    decode: (json) => payoutMethodFromJson(json! as Map<String, Object?>),
    body: {
      'method': 'vpa',
      'holder_name': PayoutMethodRules.normalizeName(holderName),
      'vpa': PayoutMethodRules.normalizeVpa(vpa),
    },
    idempotencyKey: idempotencyKey,
  );

  @override
  Future<Result<PayoutMethod?>> setBank({
    required String holderName,
    required String accountNumber,
    required String ifsc,
    required IdempotencyKey idempotencyKey,
  }) => _api.put<PayoutMethod?>(
    '/v1/host/payout-method',
    decode: (json) => payoutMethodFromJson(json! as Map<String, Object?>),
    body: {
      'method': 'bank_account',
      'holder_name': PayoutMethodRules.normalizeName(holderName),
      'account_number': PayoutMethodRules.normalizeAccount(accountNumber),
      'ifsc': PayoutMethodRules.normalizeIfsc(ifsc),
    },
    idempotencyKey: idempotencyKey,
  );
}

PayoutMethod payoutMethodFromJson(Map<String, Object?> j) => PayoutMethod(
  method: j['method'] as String? ?? 'vpa',
  holderName: j['holder_name'] as String? ?? '',
  vpaMasked: j['vpa'] as String?,
  accountLast4: j['account_last4'] as String?,
  verified: j['verified'] as bool? ?? false,
  nameReview: j['name_review'] as String? ?? 'pending',
);
