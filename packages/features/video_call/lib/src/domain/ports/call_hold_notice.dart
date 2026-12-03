/// The "call on hold" notification shown while the app is in the background
/// during a live call (checklist #27). The app supplies it (it needs a
/// platform notification plugin); without one, nothing is shown.
abstract interface class CallHoldNotice {
  /// Shows an ongoing notification for the call with [peerName] that removes
  /// itself after [timeout] (the server ends the call then). Tapping it
  /// opens the app, which reopens the call screen.
  Future<void> show({required String peerName, required Duration timeout});

  /// Removes the notification (back in the app, or the call ended).
  Future<void> cancel();
}
