import 'dart:async';

import 'package:dashuri_core/dashuri_core.dart';
import 'package:dashuri_mobile/app/platform/push_notifications.dart';
import 'package:dashuri_navigation/dashuri_navigation.dart';
import 'package:feature_auth/feature_auth.dart';
import 'package:feature_notifications/feature_notifications.dart';
import 'package:flutter_test/flutter_test.dart';

import '../helpers.dart';

final class _Platform implements PushPlatform {
  bool allow = true;
  String? token = 'tok-1';
  int permissionAsks = 0;
  int deletes = 0;
  Map<String, String>? initial;
  final refresh = StreamController<String>.broadcast();
  final opened = StreamController<Map<String, String>>.broadcast();

  @override
  Future<bool> requestPermission() async {
    permissionAsks++;
    return allow;
  }

  @override
  Future<String?> getToken() async => token;

  @override
  Stream<String> get onTokenRefresh => refresh.stream;

  @override
  Future<void> deleteToken() async => deletes++;

  @override
  Stream<Map<String, String>> get onOpened => opened.stream;

  @override
  Future<Map<String, String>?> initialOpened() async => initial;

  Future<void> close() async {
    await refresh.close();
    await opened.close();
  }
}

final class _Repo implements NotificationsRepository {
  final registered = <(String, String)>[];
  Result<void> result = const Success(null);

  @override
  Future<Result<void>> registerDevice({
    required String token,
    required String platform,
  }) async {
    registered.add((token, platform));
    return result;
  }

  @override
  dynamic noSuchMethod(Invocation invocation) => super.noSuchMethod(invocation);
}

Future<void> _settle() => Future<void>.delayed(Duration.zero);

void main() {
  late _Platform platform;
  late _Repo repo;
  late List<String> opened;
  late StreamController<SessionState> session;
  late PushNotificationsBinding binding;

  final signedIn = SessionSignedIn(
    session: testSession,
    account: accountWith(),
  );

  setUp(() {
    platform = _Platform();
    repo = _Repo();
    opened = [];
    session = StreamController<SessionState>();
    binding = PushNotificationsBinding(
      platform: platform,
      register: RegisterDevice(repo),
      open: opened.add,
    );
  });

  tearDown(() async {
    await binding.dispose();
    await platform.close();
    unawaited(session.close()); // never listened to in some tests
  });

  test('chat notifications open the conversation, others the inbox', () {
    expect(
      pushTarget({'kind': 'message', 'conversation_id': 'c-1'}),
      RoutePaths.withParams(RoutePaths.conversation, {'conversationId': 'c-1'}),
    );
    expect(
      pushTarget({'kind': 'host_approved', 'notification_id': 'n-1'}),
      RoutePaths.notifications,
    );
    expect(pushTarget({'kind': 'incoming_call', 'call_id': 'x'}), isNull);
    expect(
      pushTarget({'kind': 'favourite_online', 'host_id': 'h-1'}),
      '/hosts/h-1',
    );
    expect(pushTarget({'kind': 'message'}), isNull);
  });

  test('registers the token once per signed-in user, and on refresh', () async {
    binding.bind(session.stream, const SessionUnknown());
    await _settle();
    expect(repo.registered, isEmpty, reason: 'not signed in');

    session.add(signedIn);
    await _settle();
    expect(platform.permissionAsks, 1);
    expect(repo.registered, [('tok-1', 'android')]);

    session.add(signedIn); // account refresh, same user
    await _settle();
    expect(repo.registered, hasLength(1));

    platform.refresh.add('tok-2');
    await _settle();
    expect(repo.registered.last, ('tok-2', 'android'));
  });

  test('still registers when notifications are not allowed', () async {
    platform.allow = false;
    binding.bind(session.stream, signedIn);
    await _settle();
    expect(repo.registered, [('tok-1', 'android')]);
  });

  test('a failed registration does not throw', () async {
    repo.result = const Err(NetworkFailure());
    binding.bind(session.stream, signedIn);
    await _settle();
    expect(repo.registered, hasLength(1));
  });

  test('sign-out deletes the token and stops refresh registrations', () async {
    binding.bind(session.stream, signedIn);
    await _settle();
    session.add(const SessionSignedOut());
    await _settle();
    expect(platform.deletes, 1);
    platform.refresh.add('tok-3');
    await _settle();
    expect(repo.registered, hasLength(1));
  });

  test('a tap while signed in opens the chat', () async {
    binding.bind(session.stream, signedIn);
    await _settle();
    platform.opened.add({'kind': 'message', 'conversation_id': 'c-9'});
    await _settle();
    expect(opened, [
      RoutePaths.withParams(RoutePaths.conversation, {'conversationId': 'c-9'}),
    ]);
  });

  test('the notification that launched the app opens after sign-in', () async {
    platform.initial = {'kind': 'message', 'conversation_id': 'c-5'};
    binding.bind(session.stream, const SessionUnknown());
    await _settle();
    expect(opened, isEmpty);
    session.add(signedIn);
    await _settle();
    expect(opened, [
      RoutePaths.withParams(RoutePaths.conversation, {'conversationId': 'c-5'}),
    ]);
  });
}
