import 'package:bloc/bloc.dart';
import 'package:dashuri_core/dashuri_core.dart';
import 'package:equatable/equatable.dart';

import '../domain/entities/payout_method.dart';
import '../domain/usecases/get_payout_method.dart';
import '../domain/usecases/set_upi_payout_method.dart';

enum PayoutMethodPhase {
  loading,
  loadFailed,

  /// Withdrawals are not open yet (H20 placeholder).
  disabled,

  /// Showing the saved method (or none) with an Add / Change button.
  viewing,

  /// The UPI form is open.
  editing,
  saving,
}

final class HostPayoutMethodState extends Equatable {
  const HostPayoutMethodState({
    this.phase = PayoutMethodPhase.loading,
    this.method,
    this.nameError = false,
    this.vpaError = false,
    this.failure,
    this.justSaved = false,
  });

  final PayoutMethodPhase phase;
  final PayoutMethod? method;
  final bool nameError;
  final bool vpaError;
  final Failure? failure;
  final bool justSaved;

  HostPayoutMethodState copyWith({
    PayoutMethodPhase? phase,
    PayoutMethod? method,
    bool nameError = false,
    bool vpaError = false,
    Failure? failure,
    bool justSaved = false,
  }) => HostPayoutMethodState(
    phase: phase ?? this.phase,
    method: method ?? this.method,
    nameError: nameError,
    vpaError: vpaError,
    failure: failure,
    justSaved: justSaved,
  );

  @override
  List<Object?> get props => [
    phase,
    method,
    nameError,
    vpaError,
    failure,
    justSaved,
  ];
}

/// H20 payout method: the host adds the UPI id payouts go to. One
/// idempotency key per entered UPI id, reused on retry.
final class HostPayoutMethodCubit extends Cubit<HostPayoutMethodState> {
  HostPayoutMethodCubit(this._get, this._setUpi, {this.payoutsEnabled = true})
    : super(const HostPayoutMethodState());

  final GetPayoutMethod _get;
  final SetUpiPayoutMethod _setUpi;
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
    final intent =
        '${PayoutMethodRules.normalizeName(holderName)}|${PayoutMethodRules.normalizeVpa(vpa)}';
    if (_keyFor != intent) {
      _key = IdempotencyKey.generate();
      _keyFor = intent;
    }
    emit(state.copyWith(phase: PayoutMethodPhase.saving));
    final r = await _setUpi((
      holderName: holderName,
      vpa: vpa,
      idempotencyKey: _key!,
    ));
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
            failure: failure,
          ),
        );
    }
  }
}
