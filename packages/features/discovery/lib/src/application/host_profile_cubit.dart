import 'package:bloc/bloc.dart';
import 'package:dashuri_core/dashuri_core.dart';
import 'package:equatable/equatable.dart';

import '../domain/repositories/discovery_repository.dart';
import '../domain/usecases/get_host_profile.dart';

sealed class HostProfileState extends Equatable {
  const HostProfileState();

  @override
  List<Object?> get props => [];
}

final class HostProfileLoading extends HostProfileState {
  const HostProfileLoading();
}

final class HostProfileFailed extends HostProfileState {
  const HostProfileFailed(this.failure);

  final Failure failure;

  @override
  List<Object?> get props => [failure];
}

final class HostProfileLoaded extends HostProfileState {
  const HostProfileLoaded(this.view, {this.notice});

  final HostProfileView view;

  /// A one-off message to show (saved / removed / failed); null when none.
  final String? notice;

  HostProfileLoaded withFavourite(bool saved, {String? notice}) =>
      HostProfileLoaded((
        profile: view.profile.copyWith(isFavourite: saved),
        balance: view.balance,
        approxPaisePerDiamondMilli: view.approxPaisePerDiamondMilli,
      ), notice: notice);

  /// "≈ ₹x/min" in paise, or null when the server sent no basis (D-07).
  int? get approxPaisePerMinute {
    final milli = view.approxPaisePerDiamondMilli;
    return milli == null
        ? null
        : (view.profile.card.ratePerMinute * milli / 1000).round();
  }

  /// Talk-time hint = balance ÷ rate (display only).
  int? get talkTimeSeconds {
    final b = view.balance, rate = view.profile.card.ratePerMinute;
    return b == null || rate <= 0 ? null : b * 60 ~/ rate;
  }

  @override
  List<Object?> get props => [view, notice];
}

/// C07–C09 host profile.
// Not final: page tests mock it.
class HostProfileCubit extends Cubit<HostProfileState> {
  HostProfileCubit(this._get, [this._repo]) : super(const HostProfileLoading());

  final GetHostProfile _get;
  final DiscoveryRepository? _repo;
  bool _saving = false;

  /// Saves or removes the host (optimistic; reverted on failure).
  Future<void> toggleFavourite() async {
    final s = state;
    final repo = _repo;
    if (s is! HostProfileLoaded || repo == null || _saving) return;
    _saving = true;
    final save = !s.view.profile.isFavourite;
    final name = s.view.profile.card.displayName;
    emit(s.withFavourite(save));
    final id = s.view.profile.card.userId;
    final result = save
        ? await repo.saveFavourite(id)
        : await repo.removeFavourite(id);
    _saving = false;
    if (isClosed) return;
    final now = state;
    if (now is! HostProfileLoaded) return;
    emit(switch (result) {
      Success() => now.withFavourite(
        save,
        notice: save
            ? "Saved. We'll tell you when $name is online."
            : 'Removed from saved hosts.',
      ),
      Err(:final failure) => now.withFavourite(
        !save,
        notice:
            failure is BusinessRuleFailure &&
                failure.code == 'too_many_favourites'
            ? 'You can save up to 100 hosts. Remove one first.'
            : "Couldn't update saved hosts. Try again.",
      ),
    });
  }

  Future<void> load(String userId) async {
    emit(const HostProfileLoading());
    final result = await _get(userId);
    emit(switch (result) {
      Success(:final value) => HostProfileLoaded(value),
      Err(:final failure) => HostProfileFailed(failure),
    });
  }
}
