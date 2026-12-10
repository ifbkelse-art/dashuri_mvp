import 'package:bloc/bloc.dart';
import 'package:dashuri_core/dashuri_core.dart';
import 'package:equatable/equatable.dart';

import '../domain/entities/host_earnings.dart';
import '../domain/entities/host_status.dart';
import '../domain/usecases/get_host_status.dart';

enum HostRateStatus { loading, loadFailed, ready }

final class HostRateState extends Equatable {
  const HostRateState({
    this.status = HostRateStatus.loading,
    this.host,
    this.failure,
  });

  final HostRateStatus status;
  final HostStatus? host;
  final Failure? failure;

  /// The price customers pay this host, set by the level (server value).
  int get rate => host?.ratePerMinute ?? BeanRules.levelPrices.first;
  int? get level => host?.level;

  /// The next level's price; null at the top price.
  int? get nextLevelRate => host?.nextLevelMaxRatePerMinute;
  int get beansPerMinute => BeanRules.beansPerMinute(rate);
  bool get isVerified => host?.isVerified ?? false;

  @override
  List<Object?> get props => [status, host, failure];
}

/// H10 your price (Economy V2, 10 Dec 2026): the host's level sets it and
/// hosts cannot change it. Read-only: GET /v1/host.
final class HostRateCubit extends Cubit<HostRateState> {
  HostRateCubit(this._getHostStatus) : super(const HostRateState());

  final GetHostStatus _getHostStatus;

  Future<void> load() async {
    emit(const HostRateState());
    final result = await _getHostStatus(const NoInput());
    if (isClosed) return;
    emit(switch (result) {
      Success(:final value) => HostRateState(
        status: HostRateStatus.ready,
        host: value,
      ),
      Err(:final failure) => HostRateState(
        status: HostRateStatus.loadFailed,
        failure: failure,
      ),
    });
  }
}
