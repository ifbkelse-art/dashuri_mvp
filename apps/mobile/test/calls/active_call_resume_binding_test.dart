import 'dart:async';

import 'package:dashuri_mobile/app/calls/active_call_resume_binding.dart';
import 'package:feature_auth/feature_auth.dart';
import 'package:flutter_test/flutter_test.dart';

import '../helpers.dart';

// QA 2 Dec 2026: a force-closed host reopened on Host Home while the call
// was still live, and the customer waited on a paused call until the 90 s
// timeout. The app now returns to a live call at sign-in and on resume.
void main() {
  late String? liveCall;
  late bool screenOpen;
  late List<String> opened;
  late int lookups;

  ActiveCallResumeBinding make() => ActiveCallResumeBinding(
    findLiveCall: () async {
      lookups++;
      return liveCall;
    },
    open: opened.add,
    isCallScreenOpen: () => screenOpen,
  );

  final signedIn = SessionSignedIn(
    session: testSession,
    account: accountWith(),
  );

  setUp(() {
    liveCall = null;
    screenOpen = false;
    opened = [];
    lookups = 0;
  });

  test('opens a live call once the signed-in account is loaded', () async {
    liveCall = 'c1';
    final b = make();
    final changes = StreamController<SessionState>();
    addTearDown(changes.close);
    b.bind(changes.stream, const SessionUnknown());
    // Account not loaded yet: wait.
    changes.add(SessionSignedIn(session: testSession, account: null));
    await Future<void>.delayed(Duration.zero);
    expect(lookups, 0);

    changes.add(signedIn);
    await Future<void>.delayed(Duration.zero);
    expect(opened, ['c1']);

    // An account refresh for the same user does not look again.
    changes.add(signedIn);
    await Future<void>.delayed(Duration.zero);
    expect(lookups, 1);
    await b.dispose();
  });

  test('does nothing without a live call', () async {
    make().onSession(signedIn);
    await Future<void>.delayed(Duration.zero);
    expect(lookups, 1);
    expect(opened, isEmpty);
  });

  // Build 9 regression: the router did not report pushed pages, so every
  // resume stacked another call screen on the same call (frozen video,
  // mute not working, the same user joined four times).
  test('never opens a call screen while one is open', () async {
    liveCall = 'c1';
    screenOpen = true;
    final b = make()..onSession(signedIn);
    await Future<void>.delayed(Duration.zero);
    expect(lookups, 0, reason: 'does not even look');
    for (var i = 0; i < 4; i++) {
      b.onResume();
      await Future<void>.delayed(Duration.zero);
    }
    expect(opened, isEmpty);
    await b.dispose();
  });

  test('a screen that opens during the lookup wins', () async {
    liveCall = 'c1';
    final b = ActiveCallResumeBinding(
      findLiveCall: () async {
        screenOpen = true; // e.g. the incoming-call screen opened meanwhile
        return liveCall;
      },
      open: opened.add,
      isCallScreenOpen: () => screenOpen,
    )..onSession(signedIn);
    await Future<void>.delayed(Duration.zero);
    expect(opened, isEmpty);
    await b.dispose();
  });

  test('checks again on every resume while signed in', () async {
    final b = make()..onSession(signedIn);
    await Future<void>.delayed(Duration.zero);
    expect(opened, isEmpty);

    liveCall = 'c2';
    b.onResume();
    await Future<void>.delayed(Duration.zero);
    expect(opened, ['c2']);

    // Signed out: resume does nothing.
    b.onSession(const SessionSignedOut());
    b.onResume();
    await Future<void>.delayed(Duration.zero);
    expect(opened, ['c2']);
  });

  test('a failed lookup is swallowed and retried on the next resume', () async {
    var fail = true;
    final b = ActiveCallResumeBinding(
      findLiveCall: () async {
        if (fail) throw StateError('offline');
        return 'c3';
      },
      open: opened.add,
      isCallScreenOpen: () => screenOpen,
    )..onSession(signedIn);
    await Future<void>.delayed(Duration.zero);
    expect(opened, isEmpty);
    fail = false;
    b.onResume();
    await Future<void>.delayed(Duration.zero);
    expect(opened, ['c3']);
  });
}
