import 'dart:async';

import 'package:feature_auth/feature_auth.dart';

/// Brings the user back to a call that is still live on the server.
///
/// If the app was killed or backgrounded during a call (QA 2 Dec 2026: a
/// force-closed host reopened on Host Home while the call was still running,
/// and the other person waited on a paused call until the 90 s timeout), it
/// checks for a live call:
///
/// - once each time a user signs in (including a restored session at start);
/// - every time the app returns to the foreground while signed in.
///
/// When one exists and no call screen is open, [open] is called with its id;
/// the call screen then rejoins media or lets the user end it. Errors are
/// swallowed: the next start or resume retries.
///
/// [isCallScreenOpen] must come from the call screens themselves
/// (CallScreenRegistry), not from the router: go_router's location leaves
/// out pushed pages, and build 9 stacked a new call screen on every resume.
final class ActiveCallResumeBinding {
  ActiveCallResumeBinding({
    required Future<String?> Function() findLiveCall,
    required void Function(String callId) open,
    required bool Function() isCallScreenOpen,
  }) : _findLiveCall = findLiveCall,
       _open = open,
       _isCallScreenOpen = isCallScreenOpen;

  final Future<String?> Function() _findLiveCall;
  final void Function(String callId) _open;
  final bool Function() _isCallScreenOpen;
  StreamSubscription<SessionState>? _subscription;
  String? _userId;
  bool _checking = false;

  /// Follows [changes], applying [current] first.
  void bind(Stream<SessionState> changes, SessionState current) {
    unawaited(_subscription?.cancel());
    _subscription = changes.listen(onSession);
    onSession(current);
  }

  /// Public for tests.
  void onSession(SessionState state) {
    switch (state) {
      case SessionSignedIn(:final session, :final account) when account != null:
        if (session.userId == _userId) return;
        _userId = session.userId;
        unawaited(check());
      case SessionSignedIn():
        break; // account not loaded yet; checked once it is
      case SessionSignedOut() || SessionUnknown():
        _userId = null;
    }
  }

  /// Call when the app returns to the foreground.
  void onResume() {
    if (_userId != null) unawaited(check());
  }

  /// Public for tests.
  Future<void> check() async {
    if (_checking || _isCallScreenOpen()) return;
    _checking = true;
    try {
      final callId = await _findLiveCall();
      if (callId == null || _userId == null) return;
      // Checked again: a call screen may have opened during the lookup.
      if (_isCallScreenOpen()) return;
      _open(callId);
    } on Object {
      // Next start or resume retries.
    } finally {
      _checking = false;
    }
  }

  Future<void> dispose() async => _subscription?.cancel();
}
