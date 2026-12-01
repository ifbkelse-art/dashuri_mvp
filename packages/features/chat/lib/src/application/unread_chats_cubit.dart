import 'dart:async';

import 'package:bloc/bloc.dart';
import 'package:dashuri_core/dashuri_core.dart';

import '../domain/usecases/chat_extras.dart';
import '../domain/usecases/list_conversations.dart';

/// Total unread chat messages, for the badge on the Chats tab.
///
/// Refreshes on `chat.message` realtime hints, on [refresh] (app resumed, tab
/// changed) and every [pollEvery] while it is alive, so reading a chat clears
/// the badge even if no hint arrives. A failed fetch keeps the last count: a
/// flaky connection never makes the badge vanish or jump.
// Not final: widget tests mock cubits.
class UnreadChatsCubit extends Cubit<int> {
  UnreadChatsCubit(
    this._listConversations,
    this._watchHints, {
    this.pollEvery = const Duration(seconds: 30),
  }) : super(0);

  final ListConversations _listConversations;
  final WatchChatHints _watchHints;
  final Duration pollEvery;

  /// One page covers the unread chats that matter for a badge.
  static const pageSize = 100;

  StreamSubscription<String>? _hints;
  Timer? _timer;
  bool _fetching = false;

  /// Fetches now and keeps the count fresh. Safe to call more than once.
  Future<void> start() async {
    _hints ??= _watchHints(const NoInput()).listen((_) => refresh());
    _timer ??= Timer.periodic(pollEvery, (_) => refresh());
    await refresh();
  }

  Future<void> refresh() async {
    if (_fetching || isClosed) return;
    _fetching = true;
    try {
      final result = await _listConversations(
        const PageRequest(limit: pageSize),
      );
      if (isClosed) return;
      if (result case Success(:final value)) {
        emit(value.items.fold<int>(0, (sum, c) => sum + c.unreadCount));
      }
    } finally {
      _fetching = false;
    }
  }

  @override
  Future<void> close() async {
    _timer?.cancel();
    await _hints?.cancel();
    return super.close();
  }
}
