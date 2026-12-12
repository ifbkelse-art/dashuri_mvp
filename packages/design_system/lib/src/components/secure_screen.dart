import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';

/// Blocks screenshots and screen recording while [child] is on screen.
///
/// Android: sets FLAG_SECURE on the window (screenshots and recordings show
/// black, and the Recents thumbnail is hidden). iOS has no equivalent; the
/// call does nothing there.
///
/// Use it only on screens that show other people: the video call, the full
/// arrival photo and host profile photos. Wallet, Diamonds and billing
/// screens stay open on purpose, so users can send support screenshots.
///
/// Nested screens (a photo viewer opened over a profile) are counted, so
/// closing the inner one keeps the outer one protected.
class SecureScreen extends StatefulWidget {
  const SecureScreen({required this.child, super.key});

  final Widget child;

  /// Screens currently asking for protection (for tests).
  @visibleForTesting
  static int get activeCount => _active;

  static int _active = 0;
  static const _channel = MethodChannel('dashuri/secure_screen');

  static void _set({required bool secure}) => unawaited(
    _channel
        .invokeMethod<void>('setSecure', secure)
        // No platform side (iOS, desktop, tests): nothing to protect.
        .catchError((_) {}),
  );

  @override
  State<SecureScreen> createState() => _SecureScreenState();
}

class _SecureScreenState extends State<SecureScreen> {
  @override
  void initState() {
    super.initState();
    if (SecureScreen._active++ == 0) SecureScreen._set(secure: true);
  }

  @override
  void dispose() {
    if (--SecureScreen._active == 0) SecureScreen._set(secure: false);
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => widget.child;
}
