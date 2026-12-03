import 'package:feature_video_call/feature_video_call.dart';
import 'package:flutter_local_notifications/flutter_local_notifications.dart';

/// Android "call on hold" notification (checklist #27): shown when the app
/// leaves the foreground during a live call. It counts down the 45 seconds
/// the server allows and removes itself when they run out (the server ends
/// and settles the call then). Tapping it opens the app, which reopens the
/// call screen (ActiveCallResumeBinding).
final class LocalCallHoldNotice implements CallHoldNotice {
  LocalCallHoldNotice([FlutterLocalNotificationsPlugin? plugin])
    : _plugin = plugin ?? FlutterLocalNotificationsPlugin();

  final FlutterLocalNotificationsPlugin _plugin;
  Future<bool?>? _ready;

  static const _id = 4527;

  Future<bool?> _init() => _ready ??= _plugin.initialize(
    settings: const InitializationSettings(
      android: AndroidInitializationSettings('@mipmap/ic_launcher_foreground'),
    ),
  );

  @override
  Future<void> show({
    required String peerName,
    required Duration timeout,
  }) async {
    await _init();
    final who = peerName.isEmpty ? 'your call' : 'your call with $peerName';
    final seconds = timeout.inSeconds;
    await _plugin.show(
      id: _id,
      title: 'Call on hold',
      body:
          'Your mic is muted and your video is paused. Return within '
          '$seconds seconds or $who will end.',
      notificationDetails: NotificationDetails(
        android: AndroidNotificationDetails(
          'call_on_hold',
          'Call on hold',
          channelDescription:
              'Shown when you leave the app during a call. The call ends if '
              'you do not return in time.',
          importance: Importance.high,
          priority: Priority.high,
          category: AndroidNotificationCategory.call,
          ongoing: true,
          onlyAlertOnce: true,
          timeoutAfter: timeout.inMilliseconds,
          when: DateTime.now().add(timeout).millisecondsSinceEpoch,
          usesChronometer: true,
          chronometerCountDown: true,
          showWhen: true,
        ),
      ),
    );
  }

  @override
  Future<void> cancel() async {
    await _init();
    await _plugin.cancel(id: _id);
  }
}
