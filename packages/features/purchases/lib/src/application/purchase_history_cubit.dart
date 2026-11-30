import 'package:bloc/bloc.dart';
import 'package:dashuri_core/dashuri_core.dart';
import 'package:equatable/equatable.dart';

import '../domain/entities/purchase_history_item.dart';
import '../domain/usecases/load_purchase_history.dart';

final class PurchaseHistoryState extends Equatable {
  const PurchaseHistoryState({
    this.items = const [],
    this.loading = true,
    this.failure,
    this.nextCursor,
  });

  final List<PurchaseHistoryItem> items;
  final bool loading;
  final Failure? failure;
  final String? nextCursor;

  bool get hasMore => nextCursor != null;

  @override
  List<Object?> get props => [items, loading, failure, nextCursor];
}

/// Purchase history (server records only).
// Not final: page tests mock cubits.
class PurchaseHistoryCubit extends Cubit<PurchaseHistoryState> {
  PurchaseHistoryCubit(this._load) : super(const PurchaseHistoryState());

  final LoadPurchaseHistory _load;

  Future<void> refresh() => _fetch(null, const []);

  Future<void> loadMore() async {
    if (state.loading || state.nextCursor == null) return;
    await _fetch(state.nextCursor, state.items);
  }

  Future<void> _fetch(String? cursor, List<PurchaseHistoryItem> keep) async {
    emit(PurchaseHistoryState(items: keep, nextCursor: state.nextCursor));
    final r = await _load(cursor);
    if (isClosed) return;
    emit(switch (r) {
      Success(:final value) => PurchaseHistoryState(
        items: [...keep, ...value.items],
        loading: false,
        nextCursor: value.nextCursor,
      ),
      Err(:final failure) => PurchaseHistoryState(
        items: keep,
        loading: false,
        failure: failure,
        nextCursor: cursor,
      ),
    });
  }
}
