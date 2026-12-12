import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';

/// Keeps the screen on while [child] is shown (Android FLAG_KEEP_SCREEN_ON).
///
/// For the video call: without it the screen times out when nobody touches
/// the phone, the app counts as "left", the call is put on hold and the
/// server ends it 45 s later. Pressing the power button still locks the
/// screen as before. iOS: no platform side; does nothing.
class KeepScreenOn extends StatefulWidget {
  const KeepScreenOn({required this.child, super.key});

  final Widget child;

  /// Screens currently asking to keep the screen on (for tests).
  @visibleForTesting
  static int get activeCount => _active;

  static int _active = 0;
  static const _channel = MethodChannel('dashuri/secure_screen');

  static void _set({required bool on}) => unawaited(
    _channel
        .invokeMethod<void>('setKeepScreenOn', on)
        // No platform side (iOS, desktop, tests): nothing to do.
        .catchError((_) {}),
  );

  @override
  State<KeepScreenOn> createState() => _KeepScreenOnState();
}

class _KeepScreenOnState extends State<KeepScreenOn> {
  @override
  void initState() {
    super.initState();
    if (KeepScreenOn._active++ == 0) KeepScreenOn._set(on: true);
  }

  @override
  void dispose() {
    if (--KeepScreenOn._active == 0) KeepScreenOn._set(on: false);
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => widget.child;
}
