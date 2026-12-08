import 'package:bloc/bloc.dart';
import 'package:dashuri_core/dashuri_core.dart';
import 'package:equatable/equatable.dart';

import '../domain/entities/host_card.dart';
import '../domain/repositories/discovery_repository.dart';

sealed class FavouriteHostsState extends Equatable {
  const FavouriteHostsState();

  @override
  List<Object?> get props => [];
}

final class FavouriteHostsLoading extends FavouriteHostsState {
  const FavouriteHostsLoading();
}

final class FavouriteHostsFailed extends FavouriteHostsState {
  const FavouriteHostsFailed(this.failure);

  final Failure failure;

  @override
  List<Object?> get props => [failure];
}

final class FavouriteHostsLoaded extends FavouriteHostsState {
  const FavouriteHostsLoaded(this.items, {this.notice});

  /// Online first, then busy, then offline (server order).
  final List<FavouriteHost> items;

  /// A one-off message to show; null when none.
  final String? notice;

  /// Saved hosts a call can start with now.
  List<FavouriteHost> get online => [
    for (final f in items)
      if (f.card.status == HostAvailability.available) f,
  ];

  @override
  List<Object?> get props => [items, notice];
}

/// Saved hosts: the list page and the "online now" strip on Discover.
// Not final: page tests mock it.
class FavouriteHostsCubit extends Cubit<FavouriteHostsState> {
  FavouriteHostsCubit(this._repo) : super(const FavouriteHostsLoading());

  final DiscoveryRepository _repo;

  Future<void> load({bool quiet = false}) async {
    if (!quiet) emit(const FavouriteHostsLoading());
    final result = await _repo.favourites();
    if (isClosed) return;
    emit(switch (result) {
      Success(:final value) => FavouriteHostsLoaded(value),
      Err(:final failure) =>
        quiet && state is FavouriteHostsLoaded
            ? state
            : FavouriteHostsFailed(failure),
    });
  }

  /// Turns the online alert for one host on or off (optimistic).
  Future<void> setNotify(String hostId, {required bool notify}) async {
    final s = state;
    if (s is! FavouriteHostsLoaded) return;
    FavouriteHostsLoaded with_(bool n, {String? notice}) =>
        FavouriteHostsLoaded([
          for (final f in (state as FavouriteHostsLoaded).items)
            f.card.userId == hostId ? f.copyWith(notify: n) : f,
        ], notice: notice);
    emit(with_(notify));
    final result = await _repo.saveFavourite(hostId, notify: notify);
    if (isClosed || state is! FavouriteHostsLoaded) return;
    if (result is Err) {
      emit(with_(!notify, notice: "Couldn't change the alert. Try again."));
    }
  }

  /// Removes a saved host (optimistic; restored on failure).
  Future<void> remove(String hostId) async {
    final s = state;
    if (s is! FavouriteHostsLoaded) return;
    emit(
      FavouriteHostsLoaded([
        for (final f in s.items)
          if (f.card.userId != hostId) f,
      ]),
    );
    final result = await _repo.removeFavourite(hostId);
    if (isClosed) return;
    if (result is Err) {
      emit(
        FavouriteHostsLoaded(
          s.items,
          notice: "Couldn't remove this host. Try again.",
        ),
      );
    }
  }
}
