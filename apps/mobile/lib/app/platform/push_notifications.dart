import 'dart:async';

import 'package:dashuri_core/dashuri_core.dart';
import 'package:dashuri_navigation/dashuri_navigation.dart';
import 'package:feature_auth/feature_auth.dart';
import 'package:feature_notifications/feature_notifications.dart';
import 'package:firebase_core/firebase_core.dart';
import 'package:firebase_messaging/firebase_messaging.dart';

/// The parts of Firebase Cloud Messaging the app uses (a fake in tests).
abstract interface class PushPlatform {
  /// Asks for notification permission (Android 13+ shows a prompt once).
  Future<bool> requestPermission();
  Future<String?> getToken();
  Stream<String> get onTokenRefresh;

  /// Forgets this device's token; pushes sent to it stop, and the server
  /// drops it on the next send (UNREGISTERED).
  Future<void> deleteToken();

  /// Data of a notification tapped while the app was in the background.
  Stream<Map<String, String>> get onOpened;

  /// Data of the notification that launched the app, if any.
  Future<Map<String, String>?> initialOpened();
}

/// FCM implementation of [PushPlatform].
///
/// Uses the FCM registration token (getToken / onTokenRefresh), which the
/// backend's FCM HTTP v1 sender targets with `message.token`.
/// firebase_messaging 17 marks these deprecated in favour of the Firebase
/// Installation ID APIs (register / onRegistered); moving to those needs the
/// backend to send by installation ID first.
final class FirebasePushPlatform implements PushPlatform {
  // [app] is the default app started by initFirebase; FCM uses it.
  // ignore: avoid_unused_constructor_parameters
  FirebasePushPlatform(FirebaseApp app) : _m = FirebaseMessaging.instance;

  final FirebaseMessaging _m;

  static Map<String, String> _data(RemoteMessage m) =>
      m.data.map((k, v) => MapEntry(k, '$v'));

  @override
  Future<bool> requestPermission() async {
    final s = await _m.requestPermission();
    return s.authorizationStatus == AuthorizationStatus.authorized ||
        s.authorizationStatus == AuthorizationStatus.provisional;
  }

  @override
  // ignore: deprecated_member_use
  Future<String?> getToken() => _m.getToken();

  @override
  // ignore: deprecated_member_use
  Stream<String> get onTokenRefresh => _m.onTokenRefresh;

  @override
  // ignore: deprecated_member_use
  Future<void> deleteToken() => _m.deleteToken();

  @override
  Stream<Map<String, String>> get onOpened =>
      FirebaseMessaging.onMessageOpenedApp.map(_data);

  @override
  Future<Map<String, String>?> initialOpened() async {
    final m = await _m.getInitialMessage();
    return m == null ? null : _data(m);
  }
}

/// Where a tapped notification leads: a chat message opens its
/// conversation; "someone you saved is online" opens that host's profile;
/// any other inbox notification opens the inbox. Calls are
/// never pushed (founder decision, 1 Dec 2026: hosts take calls in the app).
String? pushTarget(Map<String, String> data) {
  final conversation = data['conversation_id'];
  if (data['kind'] == 'message' &&
      conversation != null &&
      conversation.isNotEmpty) {
    return RoutePaths.withParams(RoutePaths.conversation, {
      'conversationId': conversation,
    });
  }
  final host = data['host_id'];
  if (data['kind'] == 'favourite_online' && host != null && host.isNotEmpty) {
    return RoutePaths.withParams(RoutePaths.hostProfile, {'userId': host});
  }
  if (data['notification_id'] != null) return RoutePaths.notifications;
  return null;
}

/// Message notifications for the whole app:
/// - on sign-in: asks for permission, registers the FCM token with
///   PUT /v1/me/devices, and re-registers when Firebase rotates it;
/// - on sign-out: deletes the token so the next user of the phone doesn't
///   receive the previous user's notifications;
/// - a tapped notification opens its chat (after sign-in).
///
/// Failures are logged and retried at the next sign-in or app start.
final class PushNotificationsBinding {
  PushNotificationsBinding({
    required PushPlatform platform,
    required RegisterDevice register,
    required void Function(String location) open,
    AppLogger? logger,
  }) : _platform = platform,
       _register = register,
       _open = open,
       _log = logger;

  final PushPlatform _platform;
  final RegisterDevice _register;
  final void Function(String location) _open;
  final AppLogger? _log;

  StreamSubscription<SessionState>? _session;
  StreamSubscription<String>? _refresh;
  StreamSubscription<Map<String, String>>? _opened;
  String? _userId;
  String? _pending; // a tap that arrived before sign-in

  void bind(Stream<SessionState> changes, SessionState current) {
    _opened ??= _platform.onOpened.listen(_tapped);
    unawaited(
      _platform.initialOpened().then(
        (d) => d == null ? null : _tapped(d),
        onError: (Object e) => _log?.warning('push: initial message: $e'),
      ),
    );
    unawaited(_session?.cancel());
    _session = changes.listen(onSession);
    onSession(current);
  }

  /// Public for tests.
  void onSession(SessionState state) {
    switch (state) {
      case SessionSignedIn(:final session):
        if (session.userId == _userId) return;
        _userId = session.userId;
        unawaited(_enable());
        final p = _pending;
        if (p != null) {
          _pending = null;
          _open(p);
        }
      case SessionSignedOut():
        if (_userId == null) return;
        _userId = null;
        unawaited(_disable());
      case SessionUnknown():
        break;
    }
  }

  void _tapped(Map<String, String> data) {
    final target = pushTarget(data);
    if (target == null) return;
    if (_userId == null) {
      _pending = target;
    } else {
      _open(target);
    }
  }

  Future<void> _enable() async {
    try {
      if (!await _platform.requestPermission()) {
        _log?.info('push: notifications not allowed on this device');
      }
      // The token is registered even without permission: if the user turns
      // notifications on later in Settings, pushes start without a restart.
      final token = await _platform.getToken();
      if (token != null) await _send(token);
      _refresh ??= _platform.onTokenRefresh.listen((t) => unawaited(_send(t)));
    } on Object catch (e) {
      _log?.warning('push: enable failed: $e');
    }
  }

  Future<void> _send(String token) async {
    if (_userId == null) return;
    final r = await _register((token: token, platform: 'android'));
    if (r case Err(:final failure)) {
      _log?.warning('push: register device failed: ${failure.code}');
    }
  }

  Future<void> _disable() async {
    await _refresh?.cancel();
    _refresh = null;
    try {
      await _platform.deleteToken();
    } on Object catch (e) {
      _log?.warning('push: delete token failed: $e');
    }
  }

  Future<void> dispose() async {
    await _session?.cancel();
    await _refresh?.cancel();
    await _opened?.cancel();
  }
}
