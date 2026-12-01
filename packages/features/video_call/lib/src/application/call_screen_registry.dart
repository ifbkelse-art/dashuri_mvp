/// Which call screens are open right now, by call id.
///
/// The router cannot answer this reliably: go_router's current location
/// leaves out pages opened with `push`, and the call screen is one. Code that
/// opens the call screen from outside (returning to a live call on resume)
/// asks here first, so it never stacks a second screen on the same call
/// (QA 2 Dec 2026: four stacked screens froze the video and broke mute).
final class CallScreenRegistry {
  final _open = <String, int>{};

  /// Whether any call screen is open.
  bool get anyOpen => _open.isNotEmpty;

  bool isOpen(String callId) => _open.containsKey(callId);

  void opened(String callId) => _open[callId] = (_open[callId] ?? 0) + 1;

  void closed(String callId) {
    final n = (_open[callId] ?? 0) - 1;
    if (n > 0) {
      _open[callId] = n;
    } else {
      _open.remove(callId);
    }
  }
}
