import 'dart:async';

import 'package:bloc/bloc.dart';
import 'package:dashuri_core/dashuri_core.dart';
import 'package:equatable/equatable.dart';

import '../domain/entities/discovery_home.dart';
import '../domain/usecases/get_discovery_home.dart';
import '../domain/usecases/watch_balance_changes.dart';

final class DiscoveryHeaderState extends Equatable {
  const DiscoveryHeaderState({
    this.home = const DiscoveryHome(),
    this.loading = true,
  });

  final DiscoveryHome home;
  final bool loading;

  @override
  List<Object?> get props => [home, loading];
}

/// C01 header: greeting, balance pill and "Online now · N".
// Not final: page tests mock it.
class DiscoveryHeaderCubit extends Cubit<DiscoveryHeaderState> {
  DiscoveryHeaderCubit(this._getHome, {WatchBalanceChanges? watchBalance})
    : _watchBalance = watchBalance,
      super(const DiscoveryHeaderState());

  final GetDiscoveryHome _getHome;
  final WatchBalanceChanges? _watchBalance;
  StreamSubscription<void>? _balanceChanges;

  /// Loads the header. The page lives in an IndexedStack shell, so it is
  /// built once; after the first load it re-reads on every `wallet.updated`
  /// hint (purchase, call settlement, gift, refund), or the balance pill
  /// would keep showing the old number until a pull-to-refresh.
  Future<void> load() async {
    _balanceChanges ??= _watchBalance
        ?.call(const NoInput())
        .listen((_) => unawaited(load()));
    final result = await _getHome(const NoInput());
    if (isClosed) return;
    emit(
      DiscoveryHeaderState(
        home: result is Success<DiscoveryHome> ? result.value : state.home,
        loading: false,
      ),
    );
  }

  @override
  Future<void> close() async {
    await _balanceChanges?.cancel();
    return super.close();
  }
}
