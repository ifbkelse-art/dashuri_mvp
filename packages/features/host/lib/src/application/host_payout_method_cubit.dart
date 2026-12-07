import 'package:bloc/bloc.dart';
import 'package:dashuri_core/dashuri_core.dart';
import 'package:equatable/equatable.dart';

import '../domain/entities/payout_method.dart';
import '../domain/usecases/get_payout_method.dart';
import '../domain/usecases/set_payout_method.dart';

enum PayoutMethodPhase {
  loading,
  loadFailed,

  /// Withdrawals are not open yet (H20 placeholder).
  disabled,

  /// Showing the saved method (or none) with an Add / Change button.
  viewing,

  /// The UPI / bank form is open.
  editing,
  saving,
}

final class HostPayoutMethodState extends Equatable {
  const HostPayoutMethodState({
    this.phase = PayoutMethodPhase.loading,
    this.method,
    this.nameError = false,
    this.vpaError = false,
    this.accountError = false,
    this.confirmError = false,
    this.ifscError = false,
    this.failure,
    this.justSaved = false,
  });

  final PayoutMethodPhase phase;
  final PayoutMethod? method;
  final bool nameError;
  final bool vpaError;
  final bool accountError;
  final bool confirmError;
  final bool ifscError;
  final Failure? failure;
  final bool justSaved;

  HostPayoutMethodState copyWith({
    PayoutMethodPhase? phase,
    PayoutMethod? method,
    bool nameError = false,
    bool vpaError = false,
    bool accountError = false,
    bool confirmError = false,
    bool ifscError = false,
    Failure? failure,
    bool justSaved = false,
  }) => HostPayoutMethodState(
    phase: phase ?? this.phase,
    method: method ?? this.method,
    nameError: nameError,
    vpaError: vpaError,
    accountError: accountError,
    confirmError: confirmError,
    ifscError: ifscError,
    failure: failure,
    justSaved: justSaved,
  );

  @override
  List<Object?> get props => [
    phase,
    method,
    nameError,
    vpaError,
    accountError,
    confirmError,
    ifscError,
    failure,
    justSaved,
  ];
}

/// H20 payout method: the host adds the UPI id or bank account payouts go to.
/// One idempotency key per entered destination, reused on retry.
final class HostPayoutMethodCubit extends Cubit<HostPayoutMethodState> {
  HostPayoutMethodCubit(this._get, this._setUpi, {this.payoutsEnabled = true})
    : super(const HostPayoutMethodState());

  final GetPayoutMethod _get;
  final SetPayoutMethod _setUpi;
  final bool payoutsEnabled;
  IdempotencyKey? _key;
  String? _keyFor;

  Future<void> load() async {
    if (!payoutsEnabled) {
      emit(const HostPayoutMethodState(phase: PayoutMethodPhase.disabled));
      return;
    }
    emit(const HostPayoutMethodState());
    final r = await _get(const NoInput());
    if (isClosed) return;
    emit(switch (r) {
      Success(:final value) => HostPayoutMethodState(
        phase: PayoutMethodPhase.viewing,
        method: value,
      ),
      Err(:final failure) when failure.code == 'payouts_not_enabled' =>
        const HostPayoutMethodState(phase: PayoutMethodPhase.disabled),
      Err(:final failure) => HostPayoutMethodState(
        phase: PayoutMethodPhase.loadFailed,
        failure: failure,
      ),
    });
  }

  void edit() => emit(state.copyWith(phase: PayoutMethodPhase.editing));

  void cancel() => emit(state.copyWith(phase: PayoutMethodPhase.viewing));

  Future<void> save({required String holderName, required String vpa}) async {
    final nameOk = PayoutMethodRules.validName(holderName);
    final vpaOk = PayoutMethodRules.validVpa(vpa);
    if (!nameOk || !vpaOk) {
      emit(
        state.copyWith(
          phase: PayoutMethodPhase.editing,
          nameError: !nameOk,
          vpaError: !vpaOk,
        ),
      );
      return;
    }
    await _send(
      '${PayoutMethodRules.normalizeName(holderName)}|${PayoutMethodRules.normalizeVpa(vpa)}',
      (key) => _setUpi((holderName: holderName, vpa: vpa, idempotencyKey: key)),
    );
  }

  /// The account number is typed twice: a wrong digit would send money to
  /// someone else.
  Future<void> saveBank({
    required String holderName,
    required String accountNumber,
    required String confirmAccountNumber,
    required String ifsc,
  }) async {
    final nameOk = PayoutMethodRules.validName(holderName);
    final accountOk = PayoutMethodRules.validAccount(accountNumber);
    final confirmOk =
        PayoutMethodRules.normalizeAccount(accountNumber) ==
        PayoutMethodRules.normalizeAccount(confirmAccountNumber);
    final ifscOk = PayoutMethodRules.validIfsc(ifsc);
    if (!nameOk || !accountOk || !confirmOk || !ifscOk) {
      emit(
        state.copyWith(
          phase: PayoutMethodPhase.editing,
          nameError: !nameOk,
          accountError: !accountOk,
          confirmError: !confirmOk,
          ifscError: !ifscOk,
        ),
      );
      return;
    }
    await _send(
      '${PayoutMethodRules.normalizeName(holderName)}|'
      '${PayoutMethodRules.normalizeAccount(accountNumber)}|'
      '${PayoutMethodRules.normalizeIfsc(ifsc)}',
      (key) => _setUpi.bank(
        holderName: holderName,
        accountNumber: accountNumber,
        ifsc: ifsc,
        idempotencyKey: key,
      ),
    );
  }

  Future<void> _send(
    String intent,
    Future<Result<PayoutMethod?>> Function(IdempotencyKey key) request,
  ) async {
    if (_keyFor != intent) {
      _key = IdempotencyKey.generate();
      _keyFor = intent;
    }
    emit(state.copyWith(phase: PayoutMethodPhase.saving));
    final r = await request(_key!);
    if (isClosed) return;
    switch (r) {
      case Success(:final value):
        _key = null;
        _keyFor = null;
        emit(
          HostPayoutMethodState(
            phase: PayoutMethodPhase.viewing,
            method: value,
            justSaved: true,
          ),
        );
      case Err(:final failure) when failure.code == 'payouts_not_enabled':
        emit(const HostPayoutMethodState(phase: PayoutMethodPhase.disabled));
      case Err(:final failure):
        final fields = failure is ValidationFailure
            ? failure.fieldErrors
            : const <String, String>{};
        emit(
          state.copyWith(
            phase: PayoutMethodPhase.editing,
            nameError: fields.containsKey('holder_name'),
            vpaError: fields.containsKey('vpa'),
            accountError: fields.containsKey('account_number'),
            ifscError: fields.containsKey('ifsc'),
            failure: failure,
          ),
        );
    }
  }
}
