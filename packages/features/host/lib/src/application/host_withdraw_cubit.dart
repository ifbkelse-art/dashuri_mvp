import 'package:bloc/bloc.dart';
import 'package:dashuri_core/dashuri_core.dart';
import 'package:equatable/equatable.dart';

import '../domain/entities/host_earnings.dart';
import '../domain/entities/payout_method.dart';
import '../domain/entities/withdrawal.dart';
import '../domain/usecases/get_earnings.dart';
import '../domain/usecases/get_host_status.dart';
import '../domain/usecases/get_payout_method.dart';
import '../domain/usecases/request_withdrawal.dart';

enum WithdrawPhase {
  loading,
  loadFailed,

  /// H25: less than 1,00,000 Beans withdrawable.
  belowMinimum,

  /// H16: choose an amount (H17 confirm is a sheet over it).
  editing,
  submitting,

  /// H18: request accepted.
  requested,

  /// H21: the server answered `payouts_not_enabled` (503) until launch.
  payoutsDisabled,
}

enum WithdrawAmountError { belowMinimum, aboveAvailable }

final class HostWithdrawState extends Equatable {
  const HostWithdrawState({
    this.phase = WithdrawPhase.loading,
    this.earnings,
    this.beans = 0,
    this.amountError,
    this.withdrawal,
    this.failure,
    this.verified,
    this.payoutMethod,
    this.methodKnown = false,
  });

  final WithdrawPhase phase;
  final HostEarnings? earnings;

  /// Selected amount in Beans.
  final int beans;
  final WithdrawAmountError? amountError;
  final Withdrawal? withdrawal;

  /// Load failure (loadFailed) or the last request failure (editing).
  final Failure? failure;

  /// Requirements shown as a checklist. [verified] is null when the status
  /// could not be read; [methodKnown] is false when the payout method could
  /// not be read (then [payoutMethod] says nothing). Display only: the server
  /// enforces every rule.
  final bool? verified;
  final PayoutMethod? payoutMethod;
  final bool methodKnown;

  /// Approximate ₹ for the selected Beans. Uses the server's paise value when
  /// the whole available balance is selected.
  int get amountPaise => earnings != null && beans == earnings!.beansAvailable
      ? earnings!.availableInrPaise
      : BeanRules.beansToPaise(beans);

  /// Processing fee on the selected amount (the server's rule; shown before
  /// the host submits).
  int get feePaise => earnings?.feeForPaise(amountPaise) ?? 0;

  /// What the host receives: the amount less the fee.
  int get netPaise => amountPaise - feePaise;

  HostWithdrawState copyWith({
    WithdrawPhase? phase,
    HostEarnings? earnings,
    int? beans,
    WithdrawAmountError? amountError,
    Withdrawal? withdrawal,
    Failure? failure,
  }) => HostWithdrawState(
    verified: verified,
    payoutMethod: payoutMethod,
    methodKnown: methodKnown,
    phase: phase ?? this.phase,
    earnings: earnings ?? this.earnings,
    beans: beans ?? this.beans,
    amountError: amountError,
    withdrawal: withdrawal ?? this.withdrawal,
    failure: failure,
  );

  @override
  List<Object?> get props => [
    phase,
    earnings,
    beans,
    amountError,
    withdrawal,
    failure,
    verified,
    payoutMethod,
    methodKnown,
  ];
}

/// H16–H18 withdraw, H21 unavailable, H25 below minimum
/// (POST /v1/host/withdrawals). One idempotency key per confirmed intent,
/// reused when the same request is retried.
final class HostWithdrawCubit extends Cubit<HostWithdrawState> {
  HostWithdrawCubit(
    this._getEarnings,
    this._requestWithdrawal, {
    this.payoutsEnabled = true,
    GetHostStatus? getHostStatus,
    GetPayoutMethod? getPayoutMethod,
  }) : _getHostStatus = getHostStatus,
       _getPayoutMethod = getPayoutMethod,
       super(const HostWithdrawState());

  /// False while withdrawals are not open: the page shows that at once
  /// (H21) instead of an amount form the server would refuse.
  final bool payoutsEnabled;

  final GetEarnings _getEarnings;
  final RequestWithdrawal _requestWithdrawal;
  final GetHostStatus? _getHostStatus;
  final GetPayoutMethod? _getPayoutMethod;
  IdempotencyKey? _key;
  int? _keyBeans;

  Future<void> load() async {
    emit(const HostWithdrawState());
    final result = await _getEarnings(const NoInput());
    if (isClosed) return;
    switch (result) {
      case Success(:final value):
        final checks = await _loadChecklist();
        if (isClosed) return;
        emit(
          HostWithdrawState(
            verified: checks.verified,
            payoutMethod: checks.method,
            methodKnown: checks.methodKnown,
            phase: !payoutsEnabled
                ? WithdrawPhase.payoutsDisabled
                : value.canWithdraw
                ? WithdrawPhase.editing
                : WithdrawPhase.belowMinimum,
            earnings: value,
            beans: value.beansAvailable,
          ),
        );
      case Err(:final failure):
        emit(
          HostWithdrawState(phase: WithdrawPhase.loadFailed, failure: failure),
        );
    }
  }

  /// Reads the two requirements for the checklist. A failed read leaves that
  /// row neutral instead of showing a wrong cross.
  Future<({bool? verified, PayoutMethod? method, bool methodKnown})>
  _loadChecklist() async {
    final statusUseCase = _getHostStatus;
    final methodUseCase = _getPayoutMethod;
    final status = statusUseCase == null
        ? null
        : await statusUseCase(const NoInput());
    final method = methodUseCase == null
        ? null
        : await methodUseCase(const NoInput());
    return (
      verified: switch (status) {
        Success(:final value) => value.isVerified,
        _ => null,
      },
      method: switch (method) {
        Success(:final value) => value,
        _ => null,
      },
      methodKnown: method is Success,
    );
  }

  static WithdrawAmountError? validate(int beans, {required int available}) {
    if (beans < BeanRules.minWithdrawalBeans) {
      return WithdrawAmountError.belowMinimum;
    }
    if (beans > available) return WithdrawAmountError.aboveAvailable;
    return null;
  }

  void setBeans(int beans) {
    final earnings = state.earnings;
    if (earnings == null || state.phase != WithdrawPhase.editing) return;
    emit(
      state.copyWith(
        beans: beans,
        amountError: validate(beans, available: earnings.beansAvailable),
      ),
    );
  }

  Future<void> submit() async {
    final earnings = state.earnings;
    if (earnings == null || state.phase != WithdrawPhase.editing) return;
    final error = validate(state.beans, available: earnings.beansAvailable);
    if (error != null) {
      emit(state.copyWith(amountError: error));
      return;
    }
    if (_keyBeans != state.beans) {
      _key = IdempotencyKey.generate();
      _keyBeans = state.beans;
    }
    emit(state.copyWith(phase: WithdrawPhase.submitting));
    final result = await _requestWithdrawal((
      beans: state.beans,
      idempotencyKey: _key!,
    ));
    if (isClosed) return;
    switch (result) {
      case Success(:final value):
        _clearKey();
        emit(state.copyWith(phase: WithdrawPhase.requested, withdrawal: value));
      case Err(:final failure) when failure.code == 'payouts_not_enabled':
        _clearKey();
        emit(state.copyWith(phase: WithdrawPhase.payoutsDisabled));
      case Err(:final failure) when failure.code == 'below_minimum_withdrawal':
        _clearKey();
        emit(state.copyWith(phase: WithdrawPhase.belowMinimum));
      case Err(:final failure)
          when failure.code == 'insufficient_available_beans':
        _clearKey();
        final fresh = await _getEarnings(const NoInput());
        if (isClosed) return;
        final updated = switch (fresh) {
          Success(:final value) => value,
          Err() => earnings,
        };
        emit(
          HostWithdrawState(
            phase: updated.canWithdraw
                ? WithdrawPhase.editing
                : WithdrawPhase.belowMinimum,
            earnings: updated,
            beans: updated.beansAvailable,
            failure: failure,
            verified: state.verified,
            payoutMethod: state.payoutMethod,
            methodKnown: state.methodKnown,
          ),
        );
      case Err(:final failure):
        // Keep the key: retrying the same amount replays the same intent.
        emit(state.copyWith(phase: WithdrawPhase.editing, failure: failure));
    }
  }

  void _clearKey() {
    _key = null;
    _keyBeans = null;
  }
}
