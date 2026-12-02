// Android emulator end-to-end tests for sign-in and session handling
// (docs/auth/GO_AUTH_PROPOSAL.md §12.6). They drive the REAL app against the
// HOSTED DEV backend (dashuri-dev Cloud Run + dev Supabase) with Firebase
// TEST phone numbers, so no SMS is ever sent and no production system is
// touched.
//
// One scenario per run (the app process and its stored session carry over
// between runs, which is what the persistence checks need):
//
//   flutter test integration_test/auth_e2e_test.dart -d emulator-5554 \
//     --dart-define-from-file=<e2e_dev.json> --dart-define=E2E_SCENARIO=register
//
// tool/e2e/run_auth_e2e.sh runs the whole sequence and the host helper.

import 'dart:io';

import 'package:dashuri_mobile/bootstrap/bootstrap.dart';
import 'package:firebase_auth/firebase_auth.dart';
import 'package:firebase_core/firebase_core.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:supabase_flutter/supabase_flutter.dart';

/// Set by --dart-define, or else asked from the host helper (flutter drive
/// path: one build, many scenarios, app data kept between them).
String scenario = const String.fromEnvironment('E2E_SCENARIO');

/// Firebase test numbers on dashuri-dev (never texted).
const loginPhone = '9999999999'; // existing dev test account, code 123456
const loginCode = '123456';

/// E2E-only registration numbers (deleted after each run). Each number has
/// the server's 3-sends-per-day limit, so the runner can pick one:
/// scenario `register:9999900002`.
const registerPhones = {'9999900001': '654321', '9999900002': '654321'};
String registerPhone = '9999900001';

/// Host helper (tool/e2e/host_helper.py) seen from the emulator.
const hostHelper = 'http://10.0.2.2:58080';

void main() {
  IntegrationTestWidgetsFlutterBinding.ensureInitialized();

  // Declared synchronously: a test declared after an await is silently
  // skipped and the driver still reports "All tests passed".
  testWidgets('auth E2E', (tester) async {
    if (scenario.isEmpty) {
      final res = await HttpClient()
          .getUrl(Uri.parse('$hostHelper/scenario'))
          .then((r) => r.close());
      scenario = (await res.transform(const SystemEncoding().decoder).join())
          .trim();
    }
    if (scenario.contains(':')) {
      registerPhone = scenario.split(':')[1];
      scenario = scenario.split(':')[0];
    }
    log('scenario=$scenario');
    await startApp(tester);
    switch (scenario) {
      case 'register':
        await register(tester);
      case 'sms_limit':
        await smsLimit(tester);
      case 'persist_signed_in':
        await expectHome(tester, 'session restored after app restart');
      case 'refresh':
        await refresh(tester);
      case 'logout':
        await logout(tester);
      case 'persist_signed_out':
        await pumpUntil(tester, find.text('Create account'));
        log('PASS signed-out state survives restart');
      case 'wrong_otp':
        await wrongOtp(tester);
      case 'login':
        await login(tester);
      case 'network_send':
        await networkDuringSend(tester);
      case 'suspended':
        await pumpUntil(tester, find.text('Account status'));
        expect(find.text('Discover'), findsNothing);
        log('PASS suspended account is held on the account status page');
      case 'unsuspended':
        await expectHome(
          tester,
          'access returns once the suspension is lifted',
        );
      default:
        fail('unknown E2E_SCENARIO "$scenario"');
    }
    // Let in-flight screen loads finish before the tree is torn down.
    // (Known app issue: DiscoveryCubit.load emits after close when Discover
    // is disposed mid-load — GO_AUTH_PROPOSAL §12.6.)
    for (var i = 0; i < 20; i++) {
      await tester.pump(const Duration(milliseconds: 250));
    }
  });
}

void log(String m) => debugPrint('E2E: $m');

Future<void> startApp(WidgetTester tester) async {
  // bootstrap() installs the app's own FlutterError hook; the test
  // framework needs its hook back to report failures.
  final testHook = FlutterError.onError;
  await bootstrap();
  FlutterError.onError = testHook;
  // Test numbers only: skip Play Integrity / reCAPTCHA on the emulator.
  await FirebaseAuth.instanceFor(
    app: Firebase.app(),
  ).setSettings(appVerificationDisabledForTesting: true);
  await tester.pump();
}

Future<void> pumpUntil(
  WidgetTester tester,
  Finder f, {
  Duration timeout = const Duration(seconds: 45),
}) async {
  final end = DateTime.now().add(timeout);
  while (DateTime.now().isBefore(end)) {
    await tester.pump(const Duration(milliseconds: 250));
    if (f.evaluate().isNotEmpty) return;
  }
  fail('timed out waiting for $f; screen shows: ${screenTexts()}');
}

Future<void> pumpGone(WidgetTester tester, Finder f) async {
  final end = DateTime.now().add(const Duration(seconds: 30));
  while (DateTime.now().isBefore(end)) {
    await tester.pump(const Duration(milliseconds: 250));
    if (f.evaluate().isEmpty) return;
  }
  fail('still showing $f');
}

Future<void> tapText(WidgetTester tester, String text) async {
  await pumpUntil(tester, find.text(text));
  final f = find.text(text).last;
  await tester.ensureVisible(f);
  await tester.pump();
  await tester.tap(f);
  await tester.pump(const Duration(milliseconds: 300));
}

Future<Duration> enterPhoneAndCode(
  WidgetTester tester,
  String phone,
  String code,
) async {
  await pumpUntil(tester, find.widgetWithText(TextField, 'Mobile number'));
  await tester.enterText(
    find.widgetWithText(TextField, 'Mobile number'),
    phone,
  );
  final sw = Stopwatch()..start();
  await tapText(tester, 'Send code');
  await pumpUntil(tester, find.text('Verify'));
  final send = sw.elapsed;
  await tester.enterText(find.widgetWithText(TextField, '6-digit code'), code);
  await tester.pump();
  sw.reset();
  // The app submits by itself on the 6th digit; tap only if it has not.
  await tester.pump(const Duration(milliseconds: 300));
  final verify = find.text('Verify');
  if (verify.evaluate().isNotEmpty) {
    await tester.tap(verify.last, warnIfMissed: false);
    await tester.pump(const Duration(milliseconds: 300));
  }
  log('timing send_code_ms=${send.inMilliseconds}');
  return sw.elapsed;
}

/// Walks whatever onboarding steps the account still needs, then expects
/// the customer home.
Future<void> finishOnboarding(WidgetTester tester) async {
  final end = DateTime.now().add(const Duration(seconds: 90));
  while (DateTime.now().isBefore(end)) {
    await tester.pump(const Duration(milliseconds: 300));
    if (find.text('Discover').evaluate().isNotEmpty) return;
    if (find.text('Choose your date of birth').evaluate().isNotEmpty ||
        find.text('Select date').evaluate().isNotEmpty) {
      await tapText(tester, 'Select date');
      await tapText(tester, 'OK');
      await tester.tap(find.byType(Checkbox));
      await tester.pump();
      await tapText(tester, 'Continue');
      log('step age gate done');
    } else if (find
        .widgetWithText(TextField, 'Display name')
        .evaluate()
        .isNotEmpty) {
      await tester.enterText(
        find.widgetWithText(TextField, 'Display name'),
        'E2E Tester',
      );
      await tapText(tester, 'Woman');
      await tapText(tester, 'Continue');
      await pumpGone(tester, find.widgetWithText(TextField, 'Display name'));
      log('step profile done');
    } else if (find.text('I agree').evaluate().isNotEmpty) {
      await tapText(tester, 'I agree');
      log('step rules done');
    } else if (find.text('Not now').evaluate().isNotEmpty) {
      await tapText(tester, 'Not now');
      log('step permissions skipped');
    } else if (find.text('Talk with hosts').evaluate().isNotEmpty) {
      await tapText(tester, 'Talk with hosts');
      await tapText(tester, 'Continue');
      log('step experience done');
    }
  }
  fail('did not reach Discover; screen shows: ${screenTexts()}');
}

String screenTexts() => find
    .byType(Text)
    .evaluate()
    .map((e) => (e.widget as Text).data)
    .whereType<String>()
    .take(15)
    .join(' | ');

Future<void> expectHome(WidgetTester tester, String why) async {
  await finishOnboarding(tester);
  expect(find.text('Create account'), findsNothing);
  log('PASS $why');
}

Future<void> register(WidgetTester tester) async {
  await tapText(tester, 'Create account');
  final verify = await enterPhoneAndCode(
    tester,
    registerPhone,
    registerPhones[registerPhone]!,
  );
  await finishOnboarding(tester);
  log('timing verify_to_next_ms=${verify.inMilliseconds}');
  final s = Supabase.instance.client.auth.currentSession;
  expect(s, isNotNull);
  log('PASS registered new account ${s!.user.id} and reached Discover');
}

Future<void> login(WidgetTester tester) async {
  await tapText(tester, 'I already have an account');
  await enterPhoneAndCode(tester, loginPhone, loginCode);
  await expectHome(tester, 'existing account logged in');
}

Future<void> wrongOtp(WidgetTester tester) async {
  await tapText(tester, 'I already have an account');
  await enterPhoneAndCode(tester, loginPhone, '000000');
  await pumpUntil(tester, find.text('Try again'));
  expect(Supabase.instance.client.auth.currentSession, isNull);
  log('PASS wrong code rejected, no session created');
  await tester.enterText(
    find.widgetWithText(TextField, '6-digit code'),
    loginCode,
  );
  await tester.pump(const Duration(milliseconds: 300));
  if (find.text('Try again').evaluate().isNotEmpty) {
    await tester.tap(find.text('Try again').last, warnIfMissed: false);
  }
  await expectHome(tester, 'correct code accepted after a wrong one');
}

Future<void> refresh(WidgetTester tester) async {
  await finishOnboarding(tester);
  final auth = Supabase.instance.client.auth;
  final before = auth.currentSession!;
  final r1 = await auth.refreshSession();
  final after = r1.session!;
  expect(after.accessToken, isNot(before.accessToken));
  expect(after.refreshToken, isNot(before.refreshToken));
  expect(after.user.id, before.user.id);
  log('PASS refresh rotated access + refresh token for the same user');
  // The app still works on the new token: open the Profile tab.
  await tapText(tester, 'Profile');
  await pumpUntil(tester, find.byTooltip('Settings'));
  log('PASS API calls succeed after refresh');
  // Supabase grants the old refresh token a short reuse interval, then
  // treats reuse as an error; record what hosted dev does.
  try {
    await auth.setSession(before.refreshToken!);
    log(
      'INFO old refresh token reused immediately → accepted (reuse interval)',
    );
  } on AuthException catch (e) {
    log('INFO old refresh token reused immediately → rejected: ${e.message}');
  }
  await tester.pump();
}

Future<void> logout(WidgetTester tester) async {
  await finishOnboarding(tester);
  final token = Supabase.instance.client.auth.currentSession!.refreshToken!;
  await tapText(tester, 'Profile');
  await pumpUntil(tester, find.byTooltip('Settings'));
  await tester.tap(find.byTooltip('Settings'));
  await tester.pump(const Duration(milliseconds: 500));
  await tapText(tester, 'Log out'); // tile
  await tapText(tester, 'Log out'); // confirm
  await pumpUntil(tester, find.text('Create account'));
  expect(Supabase.instance.client.auth.currentSession, isNull);
  log('PASS logout returns to Welcome and clears the session');
  await Future<void>.delayed(const Duration(seconds: 12));
  try {
    final r = await Supabase.instance.client.auth.setSession(token);
    fail('refresh token still valid after logout (user ${r.user?.id})');
  } on AuthException catch (e) {
    log('PASS refresh token revoked server-side after logout (${e.message})');
  }
  await Supabase.instance.client.auth.signOut(scope: SignOutScope.local);
}

Future<void> networkDuringSend(WidgetTester tester) async {
  await tapText(tester, 'I already have an account');
  await pumpUntil(tester, find.widgetWithText(TextField, 'Mobile number'));
  await tester.enterText(
    find.widgetWithText(TextField, 'Mobile number'),
    loginPhone,
  );
  final res = await HttpClient()
      .getUrl(Uri.parse('$hostHelper/net-off?secs=25'))
      .then((r) => r.close());
  expect(res.statusCode, 200);
  await Future<void>.delayed(const Duration(seconds: 3));
  await tapText(tester, 'Send code');
  // Offline: the app must show an error on the phone step, not hang.
  final end = DateTime.now().add(const Duration(seconds: 20));
  var errored = false;
  while (DateTime.now().isBefore(end)) {
    await tester.pump(const Duration(milliseconds: 250));
    final field = tester.widget<TextField>(
      find.widgetWithText(TextField, 'Mobile number'),
    );
    if (field.decoration?.errorText != null) {
      log('offline error shown: "${field.decoration!.errorText}"');
      errored = true;
      break;
    }
    if (find.text('Verify').evaluate().isNotEmpty) break;
  }
  expect(errored, isTrue, reason: 'no error shown while offline');
  log('PASS offline send shows an error and stays on the phone step');
  await Future<void>.delayed(const Duration(seconds: 25));
  // Network is back. A user retaps Send code; allow up to 3 taps and record
  // what each one shows.
  for (var attempt = 1; attempt <= 3; attempt++) {
    await tapText(tester, 'Send code');
    final end = DateTime.now().add(const Duration(seconds: 30));
    while (DateTime.now().isBefore(end) &&
        find.text('Verify').evaluate().isEmpty) {
      await tester.pump(const Duration(milliseconds: 250));
      final f = find.widgetWithText(TextField, 'Mobile number');
      if (f.evaluate().isNotEmpty &&
          tester.widget<TextField>(f).decoration?.errorText != null) {
        break;
      }
    }
    if (find.text('Verify').evaluate().isNotEmpty) {
      log('send after reconnect: code screen on attempt $attempt');
      break;
    }
    final f = find.widgetWithText(TextField, 'Mobile number');
    log(
      'send after reconnect attempt $attempt: '
      '${f.evaluate().isEmpty ? '(no field)' : tester.widget<TextField>(f).decoration?.errorText ?? 'no error, still waiting'}',
    );
  }
  await pumpUntil(tester, find.text('Verify'));
  await tester.enterText(
    find.widgetWithText(TextField, '6-digit code'),
    loginCode,
  );
  await tester.pump(const Duration(milliseconds: 300));
  if (find.text('Verify').evaluate().isNotEmpty) {
    await tester.tap(find.text('Verify').last, warnIfMissed: false);
  }
  await expectHome(tester, 'sign-in completes after the network returns');
}

/// The server allows 3 code sends per number per day; the 4th must be
/// refused with a message, and no code screen.
Future<void> smsLimit(WidgetTester tester) async {
  await tapText(tester, 'Create account');
  final field = find.widgetWithText(TextField, 'Mobile number');
  await pumpUntil(tester, field);
  await tester.enterText(field, registerPhone);
  await tapText(tester, 'Send code');
  final end = DateTime.now().add(const Duration(seconds: 30));
  String? error;
  while (DateTime.now().isBefore(end) && error == null) {
    await tester.pump(const Duration(milliseconds: 250));
    expect(find.text('Verify'), findsNothing);
    error = tester.widget<TextField>(field).decoration?.errorText;
  }
  expect(error, isNotNull, reason: 'no message after the daily limit');
  log('PASS 4th send of the day refused: "$error"');
}
