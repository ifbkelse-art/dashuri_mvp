import 'dart:async';

import 'package:bloc_test/bloc_test.dart';
import 'package:dashuri_core/dashuri_core.dart';
import 'package:feature_video_call/feature_video_call.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mocktail/mocktail.dart';

import '../helpers.dart';

class _Request extends Mock implements RequestCall {}

class _Accept extends Mock implements AcceptCall {}

class _Decline extends Mock implements DeclineCall {}

class _End extends Mock implements EndCall {}

class _Creds extends Mock implements GetCallCredentials {}

class _Watch extends Mock implements WatchCall {}

class _Get extends Mock implements GetCall {}

class _Engine extends Mock implements VideoEngine {}

class _Capture extends Mock implements CaptureModerationFrame {}

class _Submit extends Mock implements SubmitModerationFrame {}

class _Presence extends Mock implements SendCallPresence {}

class _Hold extends Mock implements CallHoldNotice {}

const _ringing = CallSession(
  callId: 'c1',
  role: CallRole.caller,
  peerUserId: 'h1',
  phase: CallPhase.ringing,
  ratePerMinute: 4000,
  billedSeconds: 0,
  diamondsCharged: 0,
  endReason: null,
);

final _creds = CallCredentials(
  provider: 'stream',
  providerCallId: 'default:c1',
  userToken: 't',
  expiresAt: DateTime.utc(2030),
);

void main() {
  late _Request request;
  late _Accept accept;
  late _Decline decline;
  late _End end;
  late _Creds creds;
  late _Watch watch;
  late _Get get;
  late _Engine engine;
  late StreamController<CallEvent> server;
  late ModerationFrameScheduler moderation;

  CallBloc build() => CallBloc(
    requestCall: request,
    acceptCall: accept,
    declineCall: decline,
    endCall: end,
    getCredentials: creds,
    watchCall: watch,
    engine: engine,
    getCall: get,
    moderation: moderation,
    refreshInterval: const Duration(hours: 1),
  );

  setUpAll(() {
    registerFallbackValue((
      hostUserId: '',
      idempotencyKey: IdempotencyKey.generate(),
    ));
    registerFallbackValue((
      callId: '',
      reason: '',
      idempotencyKey: IdempotencyKey.generate(),
    ));
    registerFallbackValue(_creds);
    registerFallbackValue(const NoInput());
    registerFallbackValue((callId: '', videoOn: false, away: false));
    registerFallbackValue(Duration.zero);
  });
  setUp(() {
    request = _Request();
    accept = _Accept();
    decline = _Decline();
    end = _End();
    creds = _Creds();
    watch = _Watch();
    get = _Get();
    engine = _Engine();
    server = StreamController<CallEvent>.broadcast();
    final capture = _Capture();
    when(() => capture(any())).thenAnswer(
      (_) async => const Err(PlatformFailure(code: 'camera_not_publishing')),
    );
    moderation = ModerationFrameScheduler(capture: capture, submit: _Submit());
    when(() => watch(any())).thenAnswer((_) => server.stream);
    when(() => engine.leave()).thenAnswer((_) async {});
    when(() => engine.events()).thenAnswer((_) => const Stream.empty());
    when(() => engine.join(any())).thenAnswer((_) async => const Success(null));
    when(
      () => engine.setMicrophoneEnabled(enabled: any(named: 'enabled')),
    ).thenAnswer((_) async {});
    when(() => creds(any())).thenAnswer((_) async => Success(_creds));
  });
  tearDown(() => server.close());

  blocTest<CallBloc, CallState>(
    'outgoing request shows ringing with the server session',
    setUp: () => when(
      () => request(any()),
    ).thenAnswer((_) async => const Success(_ringing)),
    build: build,
    act: (b) => b.add(const CallOutgoingRequested('h1')),
    expect: () => const [
      CallState(status: CallUiStatus.requesting),
      CallState(status: CallUiStatus.ringing, session: _ringing),
    ],
  );

  blocTest<CallBloc, CallState>(
    'insufficient balance is surfaced as a business-rule failure',
    setUp: () => when(() => request(any())).thenAnswer(
      (_) async =>
          const Err(BusinessRuleFailure(code: 'insufficient_diamonds')),
    ),
    build: build,
    act: (b) => b.add(const CallOutgoingRequested('h1')),
    expect: () => const [
      CallState(status: CallUiStatus.requesting),
      CallState(
        status: CallUiStatus.failed,
        failure: BusinessRuleFailure(code: 'insufficient_diamonds'),
      ),
    ],
  );

  blocTest<CallBloc, CallState>(
    'billing figures come only from server updates',
    build: build,
    seed: () => const CallState(status: CallUiStatus.active, session: _ringing),
    act: (b) => b.add(
      CallServerEventReceived(
        CallUpdated(
          session(phase: CallPhase.active, billed: 65, charged: 4333),
        ),
      ),
    ),
    verify: (b) {
      expect(b.state.session!.diamondsCharged, 4333);
      expect(b.state.session!.billedSeconds, 65);
      expect(b.state.status, CallUiStatus.active);
    },
  );

  blocTest<CallBloc, CallState>(
    'host attaches to an incoming ring, accepts and joins media',
    setUp: () {
      when(() => get('c1')).thenAnswer(
        (_) async =>
            Success(session(role: CallRole.receiver, phase: CallPhase.ringing)),
      );
      when(() => accept('c1')).thenAnswer(
        (_) async => Success(
          session(role: CallRole.receiver, phase: CallPhase.accepted),
        ),
      );
    },
    build: build,
    act: (b) async {
      b.add(const CallAttachRequested('c1', incoming: true));
      await Future<void>.delayed(Duration.zero);
      b.add(const CallIncomingAccepted('c1'));
    },
    verify: (b) {
      expect(b.state.status, CallUiStatus.connecting);
      expect(b.state.mediaJoined, isTrue);
      verify(() => engine.join(_creds)).called(1);
    },
  );

  blocTest<CallBloc, CallState>(
    'incoming attach shows the incoming status',
    setUp: () => when(() => get('c1')).thenAnswer(
      (_) async =>
          Success(session(role: CallRole.receiver, phase: CallPhase.ringing)),
    ),
    build: build,
    act: (b) => b.add(const CallAttachRequested('c1', incoming: true)),
    verify: (b) => expect(b.state.status, CallUiStatus.incoming),
  );

  blocTest<CallBloc, CallState>(
    'declining ends the call without media',
    setUp: () => when(() => decline('c1')).thenAnswer(
      (_) async =>
          Success(session(role: CallRole.receiver, phase: CallPhase.declined)),
    ),
    build: build,
    act: (b) => b.add(const CallIncomingDeclined('c1')),
    verify: (b) {
      expect(b.state.status, CallUiStatus.ended);
      expect(b.state.requestedEndReason, 'declined');
      verifyNever(() => engine.join(any()));
    },
  );

  blocTest<CallBloc, CallState>(
    'caller joins media when the server reports accepted',
    setUp: () => when(
      () => get('c1'),
    ).thenAnswer((_) async => Success(session(phase: CallPhase.ringing))),
    build: build,
    act: (b) async {
      b.add(const CallAttachRequested('c1'));
      await Future<void>.delayed(Duration.zero);
      server.add(CallUpdated(session(phase: CallPhase.accepted)));
    },
    wait: const Duration(milliseconds: 10),
    verify: (b) {
      expect(b.state.mediaJoined, isTrue);
      expect(b.state.status, CallUiStatus.connecting);
    },
  );

  blocTest<CallBloc, CallState>(
    'low balance warning comes from call.low_balance',
    build: build,
    seed: () => CallState(status: CallUiStatus.active, session: session()),
    act: (b) => b.add(const CallServerEventReceived(CallLowBalance(30))),
    expect: () => [
      CallState(
        status: CallUiStatus.active,
        session: session(),
        lowBalanceSecondsRemaining: 30,
      ),
    ],
  );

  blocTest<CallBloc, CallState>(
    'media connection loss toggles reconnecting',
    build: build,
    seed: () => CallState(status: CallUiStatus.active, session: session()),
    act: (b) => b
      ..add(const CallMediaEventReceived(MediaEvent.connectionLost))
      ..add(const CallMediaEventReceived(MediaEvent.connectionRestored)),
    expect: () => [
      CallState(
        status: CallUiStatus.active,
        session: session(),
        reconnecting: true,
      ),
      CallState(status: CallUiStatus.active, session: session()),
    ],
  );

  blocTest<CallBloc, CallState>(
    'active call inside the moderation window starts frame capture',
    build: build,
    seed: () => CallState(status: CallUiStatus.connecting, session: session()),
    act: (b) async {
      b.add(
        CallServerEventReceived(
          CallUpdated(
            session(
              moderationEnds: DateTime.now().toUtc().add(
                const Duration(minutes: 3),
              ),
            ),
          ),
        ),
      );
      await Future<void>.delayed(Duration.zero);
      expect(moderation.isRunning, isTrue);
    },
    // Closing the bloc stops the scheduler.
    verify: (_) => expect(moderation.isRunning, isFalse),
  );

  blocTest<CallBloc, CallState>(
    'reporting ends the call with reason report and stops moderation',
    setUp: () => when(
      () => end(any()),
    ).thenAnswer((_) async => Success(session(phase: CallPhase.ended))),
    build: build,
    seed: () => CallState(status: CallUiStatus.active, session: session()),
    act: (b) {
      moderation.start(
        callId: 'c1',
        windowEndsAt: DateTime.now().toUtc().add(const Duration(minutes: 3)),
      );
      b.add(const CallEndRequested(reason: 'report'));
    },
    verify: (b) {
      expect(b.state.status, CallUiStatus.ended);
      expect(b.state.requestedEndReason, 'report');
      expect(moderation.isRunning, isFalse);
      final captured =
          verify(() => end(captureAny())).captured.single
              as ({
                String callId,
                String reason,
                IdempotencyKey idempotencyKey,
              });
      expect(captured.reason, 'report');
      verify(() => engine.leave()).called(greaterThanOrEqualTo(1));
    },
  );

  // Billing presence (QA 2 Dec 2026): with the host's Wi-Fi off the
  // customer was charged for a frozen screen until Stream noticed. Each app
  // now checks in every few seconds with whether its camera is on.
  group('presence check-ins', () {
    late _Presence presence;
    late List<bool> sent;
    late List<bool> away;
    late _Hold hold;

    CallBloc withPresence() => CallBloc(
      requestCall: request,
      acceptCall: accept,
      declineCall: decline,
      endCall: end,
      getCredentials: creds,
      watchCall: watch,
      engine: engine,
      getCall: get,
      moderation: moderation,
      sendPresence: presence,
      holdNotice: hold,
      presenceInterval: const Duration(milliseconds: 20),
      refreshInterval: const Duration(hours: 1),
    );

    setUp(() {
      presence = _Presence();
      hold = _Hold();
      sent = [];
      away = [];
      when(() => presence(any())).thenAnswer((inv) async {
        final input = inv.positionalArguments.first as CallPresence;
        sent.add(input.videoOn);
        away.add(input.away);
        return const Success(null);
      });
      when(
        () => hold.show(
          peerName: any(named: 'peerName'),
          timeout: any(named: 'timeout'),
        ),
      ).thenAnswer((_) async {});
      when(hold.cancel).thenAnswer((_) async {});
      when(() => get('c1')).thenAnswer((_) async => Success(session()));
      when(
        () => engine.setCameraEnabled(enabled: any(named: 'enabled')),
      ).thenAnswer((_) async {});
      when(
        () => end(any()),
      ).thenAnswer((_) async => Success(session(phase: CallPhase.ended)));
    });

    Future<CallBloc> joined() async {
      final b = withPresence()..add(const CallAttachRequested('c1'));
      await Future<void>.delayed(const Duration(milliseconds: 5));
      expect(b.state.mediaJoined, isTrue);
      return b;
    }

    test(
      'checks in at once after joining media, then every interval',
      () async {
        final b = await joined();
        expect(sent, isNotEmpty);
        expect(sent.first, isTrue);
        await Future<void>.delayed(const Duration(milliseconds: 70));
        expect(sent.length, greaterThanOrEqualTo(3));
        await b.close();
      },
    );

    test('background and camera off check in with the camera off', () async {
      final b = await joined();
      sent.clear();
      // Latest check-in after each change (a periodic one may land first).
      b.add(const CallAppLifecycleChanged(foreground: false));
      await Future<void>.delayed(const Duration(milliseconds: 5));
      expect(sent.last, isFalse);
      b.add(const CallAppLifecycleChanged(foreground: true));
      await Future<void>.delayed(const Duration(milliseconds: 5));
      expect(sent.last, isTrue);
      b.add(const CallCameraToggled());
      await Future<void>.delayed(const Duration(milliseconds: 5));
      expect(sent.last, isFalse);
      await b.close();
    });

    // Checklist #27: leaving the app puts the call on hold for 45 s.
    test('background mutes, stops the camera, says away and notifies; '
        'back restores', () async {
      final b = await joined();
      clearInteractions(engine);
      away.clear();
      b.add(const CallAppLifecycleChanged(foreground: false));
      await Future<void>.delayed(const Duration(milliseconds: 5));
      expect(away.first, isTrue);
      verify(() => engine.setMicrophoneEnabled(enabled: false)).called(1);
      verify(() => engine.setCameraEnabled(enabled: false)).called(1);
      verify(
        () => hold.show(
          peerName: any(named: 'peerName'),
          timeout: CallBloc.awayTimeout,
        ),
      ).called(1);
      // Periodic check-ins keep saying away while in the background.
      await Future<void>.delayed(const Duration(milliseconds: 45));
      expect(away.every((a) => a), isTrue);
      b.add(const CallAppLifecycleChanged(foreground: true));
      await Future<void>.delayed(const Duration(milliseconds: 5));
      expect(away.last, isFalse);
      verify(hold.cancel).called(1);
      verify(() => engine.setMicrophoneEnabled(enabled: true)).called(1);
      verify(() => engine.setCameraEnabled(enabled: true)).called(1);
      await b.close();
    });

    test(
      'back in the app keeps the mic muted if the person muted it',
      () async {
        final b = await joined();
        b.add(const CallMicrophoneToggled());
        await Future<void>.delayed(const Duration(milliseconds: 5));
        clearInteractions(engine);
        b
          ..add(const CallAppLifecycleChanged(foreground: false))
          ..add(const CallAppLifecycleChanged(foreground: true));
        await Future<void>.delayed(const Duration(milliseconds: 10));
        verifyNever(() => engine.setMicrophoneEnabled(enabled: true));
        await b.close();
      },
    );

    test(
      'the call ending in the background removes the notification',
      () async {
        final b = await joined();
        b.add(const CallAppLifecycleChanged(foreground: false));
        await Future<void>.delayed(const Duration(milliseconds: 5));
        await b.close();
        verify(hold.cancel).called(1);
      },
    );

    test('stops when the server says the call is over', () async {
      when(() => presence(any())).thenAnswer((_) async {
        sent.add(true);
        return const Err(ConflictFailure(code: 'call_not_live'));
      });
      final b = await joined();
      await Future<void>.delayed(const Duration(milliseconds: 80));
      expect(sent, hasLength(1));
      await b.close();
    });

    test('stops when the call ends', () async {
      final b = await joined();
      b.add(const CallEndRequested());
      await Future<void>.delayed(const Duration(milliseconds: 10));
      final count = sent.length;
      await Future<void>.delayed(const Duration(milliseconds: 80));
      expect(sent.length, count);
      await b.close();
    });

    test('no check-ins before media is joined', () async {
      when(
        () => get('c1'),
      ).thenAnswer((_) async => Success(session(phase: CallPhase.ringing)));
      final b = withPresence()..add(const CallAttachRequested('c1'));
      await Future<void>.delayed(const Duration(milliseconds: 60));
      expect(sent, isEmpty);
      await b.close();
    });
  });

  // QA 2 Dec 2026: after a Wi-Fi switch the host's end request was lost and
  // the customer stayed on a paused call. The end request is now sent first,
  // retried with one idempotency key, and never waits on leaving media.
  group('ending reliably', () {
    CallBloc fast() => CallBloc(
      requestCall: request,
      acceptCall: accept,
      declineCall: decline,
      endCall: end,
      getCredentials: creds,
      watchCall: watch,
      engine: engine,
      getCall: get,
      moderation: moderation,
      refreshInterval: const Duration(hours: 1),
      endRetryDelays: const [Duration.zero, Duration.zero, Duration.zero],
    );

    blocTest<CallBloc, CallState>(
      'a network failure is retried with the same key until it succeeds',
      setUp: () {
        var calls = 0;
        when(() => end(any())).thenAnswer(
          (_) async => calls++ < 2
              ? const Err(NetworkFailure())
              : Success(session(phase: CallPhase.ended)),
        );
      },
      build: fast,
      seed: () => CallState(status: CallUiStatus.active, session: session()),
      act: (b) => b.add(const CallEndRequested()),
      // Retries yield to the event loop between attempts.
      wait: const Duration(milliseconds: 50),
      verify: (b) {
        expect(b.state.status, CallUiStatus.ended);
        expect(b.state.failure, isNull);
        final sent = verify(() => end(captureAny())).captured
            .cast<
              ({String callId, String reason, IdempotencyKey idempotencyKey})
            >();
        // Two failures, then success: three requests, one idempotency key.
        expect(sent, hasLength(3));
        expect(sent.map((x) => x.idempotencyKey).toSet(), hasLength(1));
      },
    );

    blocTest<CallBloc, CallState>(
      'a refusal the server meant is not retried',
      setUp: () => when(() => end(any())).thenAnswer(
        (_) async => const Err(ConflictFailure(code: 'call_not_live')),
      ),
      build: fast,
      seed: () => CallState(status: CallUiStatus.active, session: session()),
      act: (b) => b.add(const CallEndRequested()),
      // Retries yield to the event loop between attempts.
      wait: const Duration(milliseconds: 50),
      verify: (b) {
        expect(b.state.status, CallUiStatus.ended);
        verify(() => end(any())).called(1);
      },
    );

    blocTest<CallBloc, CallState>(
      'offline: shows the end at once and keeps retrying in the background',
      setUp: () => when(
        () => end(any()),
      ).thenAnswer((_) async => const Err(NetworkFailure())),
      build: fast,
      seed: () => CallState(status: CallUiStatus.active, session: session()),
      act: (b) => b.add(const CallEndRequested()),
      // Retries yield to the event loop between attempts.
      wait: const Duration(milliseconds: 50),
      verify: (b) {
        // The person sees the call ended right away, not an error.
        expect(b.state.status, CallUiStatus.ended);
        expect(b.state.failure, isNull);
        verify(() => end(any())).called(4); // first try + 3 background retries
      },
    );

    blocTest<CallBloc, CallState>(
      'the end request is sent even while leaving media hangs',
      setUp: () {
        final hang = Completer<void>();
        var first = true;
        when(() => engine.leave()).thenAnswer((_) {
          if (first) {
            first = false;
            return hang.future; // never completes
          }
          return Future.value();
        });
        when(
          () => end(any()),
        ).thenAnswer((_) async => Success(session(phase: CallPhase.ended)));
      },
      build: fast,
      seed: () => CallState(status: CallUiStatus.active, session: session()),
      act: (b) => b.add(const CallEndRequested()),
      wait: const Duration(milliseconds: 100),
      verify: (_) => verify(() => end(any())).called(1),
    );
  });

  blocTest<CallBloc, CallState>(
    'server ending the call leaves media and stops moderation',
    build: build,
    seed: () => CallState(status: CallUiStatus.active, session: session()),
    act: (b) => b.add(
      CallServerEventReceived(CallUpdated(session(phase: CallPhase.ended))),
    ),
    verify: (b) {
      expect(b.state.status, CallUiStatus.ended);
      // Once on the server end, once more (idempotent) on close.
      verify(() => engine.leave()).called(2);
    },
  );

  blocTest<CallBloc, CallState>(
    'microphone toggle goes through the engine',
    build: build,
    seed: () => CallState(
      status: CallUiStatus.active,
      session: session(),
      mediaJoined: true,
    ),
    act: (b) => b.add(const CallMicrophoneToggled()),
    verify: (b) {
      expect(b.state.microphoneOn, isFalse);
      verify(() => engine.setMicrophoneEnabled(enabled: false)).called(1);
    },
  );

  blocTest<CallBloc, CallState>(
    'a failed media join shows a failure',
    setUp: () {
      when(
        () => get('c1'),
      ).thenAnswer((_) async => Success(session(phase: CallPhase.accepted)));
      when(() => engine.join(any())).thenAnswer(
        (_) async => const Err(PlatformFailure(code: 'video_not_configured')),
      );
    },
    build: build,
    act: (b) => b.add(const CallAttachRequested('c1')),
    verify: (b) {
      expect(b.state.status, CallUiStatus.failed);
      expect(b.state.failure?.code, 'video_not_configured');
    },
  );

  // UI/UX pass: known bug "failed call join leaves Connecting securely…
  // stuck". A media failure must stay on the failure screen (which offers
  // End call); later server snapshots in a waiting phase must not flip it
  // back to "Connecting…" or retry the join behind the user's back.
  test('a failed media join stays failed while the server still says '
      'connecting; a terminal phase still ends it', () async {
    when(() => engine.join(any())).thenAnswer(
      (_) async => const Err(PlatformFailure(code: 'video_join_failed')),
    );
    const connecting = CallSession(
      callId: 'c1',
      role: CallRole.caller,
      peerUserId: 'h1',
      phase: CallPhase.connecting,
      ratePerMinute: 4000,
      billedSeconds: 0,
      diamondsCharged: 0,
      endReason: null,
    );
    when(() => request(any())).thenAnswer((_) async => const Success(_ringing));
    final b = build();
    b.add(const CallOutgoingRequested('h1'));
    await Future<void>.delayed(Duration.zero);
    server.add(const CallUpdated(connecting)); // accepted → join → fails
    await Future<void>.delayed(const Duration(milliseconds: 10));
    expect(b.state.status, CallUiStatus.failed);
    expect(b.state.failure?.code, 'video_join_failed');

    server.add(const CallUpdated(connecting)); // a later snapshot / refresh
    await Future<void>.delayed(const Duration(milliseconds: 10));
    expect(b.state.status, CallUiStatus.failed);
    verify(() => engine.join(any())).called(1); // no silent re-join loop
    expect(b.state.failure?.code, 'video_join_failed'); // message kept

    server.add(
      const CallUpdated(
        CallSession(
          callId: 'c1',
          role: CallRole.caller,
          peerUserId: 'h1',
          phase: CallPhase.ended,
          ratePerMinute: 4000,
          billedSeconds: 0,
          diamondsCharged: 0,
          endReason: 'connect_failed',
        ),
      ),
    );
    await Future<void>.delayed(const Duration(milliseconds: 10));
    expect(b.state.status, CallUiStatus.ended);
    await b.close();
  });

  // Video-call stability (12 Dec 2026): a call the server ended must not
  // stay on screen when its realtime "ended" message was missed.
  group('call end reaches the screen without realtime', () {
    late _Presence presence;
    late StreamController<MediaEvent> media;
    late int gets;
    late CallSession afterFirst;

    CallBloc live({Duration liveRefresh = const Duration(hours: 1)}) =>
        CallBloc(
          requestCall: request,
          acceptCall: accept,
          declineCall: decline,
          endCall: end,
          getCredentials: creds,
          watchCall: watch,
          engine: engine,
          getCall: get,
          moderation: moderation,
          sendPresence: presence,
          presenceInterval: const Duration(hours: 1),
          refreshInterval: const Duration(hours: 1),
          liveRefreshInterval: liveRefresh,
        );

    setUp(() {
      presence = _Presence();
      media = StreamController<MediaEvent>.broadcast();
      gets = 0;
      afterFirst = session(phase: CallPhase.ended, endReason: 'timeout');
      // First read (attach): live. Every later read: ended by the server.
      when(
        () => get('c1'),
      ).thenAnswer((_) async => Success(gets++ == 0 ? session() : afterFirst));
      when(() => engine.events()).thenAnswer((_) => media.stream);
      when(() => presence(any())).thenAnswer((_) async => const Success(null));
    });
    tearDown(() => media.close());

    Future<CallBloc> joined(CallBloc b) async {
      b.add(const CallAttachRequested('c1'));
      await Future<void>.delayed(const Duration(milliseconds: 10));
      expect(b.state.status, CallUiStatus.active);
      expect(b.state.mediaJoined, isTrue);
      return b;
    }

    test('a check-in answered "call not live" shows the end', () async {
      final b = await joined(live());
      when(() => presence(any())).thenAnswer(
        (_) async => const Err(BusinessRuleFailure(code: 'call_not_live')),
      );
      when(
        () => engine.setCameraEnabled(enabled: any(named: 'enabled')),
      ).thenAnswer((_) async {});
      b.add(const CallCameraToggled()); // triggers a check-in
      await Future<void>.delayed(const Duration(milliseconds: 20));
      expect(b.state.status, CallUiStatus.ended);
      expect(b.state.session!.endReason, 'timeout');
      verify(() => engine.leave()).called(greaterThanOrEqualTo(1));
      await b.close();
    });

    test('the video service dropping the call shows the end', () async {
      final b = await joined(live());
      media.add(MediaEvent.left);
      await Future<void>.delayed(const Duration(milliseconds: 20));
      expect(b.state.status, CallUiStatus.ended);
      await b.close();
    });

    test('the other person leaving re-reads the call', () async {
      final b = await joined(live());
      media.add(MediaEvent.remoteLeft);
      await Future<void>.delayed(const Duration(milliseconds: 20));
      expect(b.state.status, CallUiStatus.ended);
      await b.close();
    });

    test(
      'a live call is re-read periodically and ends with no signal at all',
      () async {
        final b = await joined(
          live(liveRefresh: const Duration(milliseconds: 30)),
        );
        expect(gets, 1);
        await Future<void>.delayed(const Duration(milliseconds: 80));
        expect(gets, greaterThanOrEqualTo(2));
        expect(b.state.status, CallUiStatus.ended);
        await b.close();
      },
    );

    test('a live re-read updates the figures only: no second join', () async {
      when(() => get('c1')).thenAnswer(
        (_) async => Success(
          gets++ == 0 ? session() : session(billed: 40, charged: 1600),
        ),
      );
      final b = await joined(
        live(liveRefresh: const Duration(milliseconds: 20)),
      );
      media.add(MediaEvent.connectionLost);
      await Future<void>.delayed(const Duration(milliseconds: 60));
      expect(b.state.status, CallUiStatus.active);
      expect(b.state.session!.billedSeconds, 40);
      expect(b.state.reconnecting, isTrue, reason: 'media state is kept');
      expect(b.state.mediaJoined, isTrue);
      verify(() => engine.join(any())).called(1);
      verify(() => creds(any())).called(1);
      await b.close();
    });

    test('an older re-read never steps the billed time back', () async {
      when(
        () => get('c1'),
      ).thenAnswer((_) async => Success(session(billed: 10)));
      final b = await joined(live());
      b.add(CallServerEventReceived(CallUpdated(session(billed: 50))));
      await Future<void>.delayed(const Duration(milliseconds: 5));
      b.add(const CallRefreshTicked());
      await Future<void>.delayed(const Duration(milliseconds: 10));
      expect(b.state.session!.billedSeconds, 50);
      await b.close();
    });

    test('an ended call stops the re-reads', () async {
      final b = await joined(
        live(liveRefresh: const Duration(milliseconds: 20)),
      );
      await Future<void>.delayed(const Duration(milliseconds: 60));
      expect(b.state.status, CallUiStatus.ended);
      final after = gets;
      await Future<void>.delayed(const Duration(milliseconds: 80));
      expect(gets, after);
      await b.close();
    });
  });

  test('cancelling before the server answers ends the created call', () async {
    final answer = Completer<Result<CallSession>>();
    when(() => request(any())).thenAnswer((_) => answer.future);
    when(
      () => end(any()),
    ).thenAnswer((_) async => Success(session(phase: CallPhase.failed)));
    final b = build()..add(const CallOutgoingRequested('h1'));
    await Future<void>.delayed(const Duration(milliseconds: 5));
    b.add(const CallEndRequested(reason: 'cancelled'));
    await Future<void>.delayed(const Duration(milliseconds: 5));
    expect(b.state.status, CallUiStatus.ended);
    answer.complete(const Success(_ringing));
    await Future<void>.delayed(const Duration(milliseconds: 10));
    final ended =
        verify(() => end(captureAny())).captured.single
            as ({String callId, String reason, IdempotencyKey idempotencyKey});
    expect(ended.callId, 'c1');
    expect(ended.reason, 'cancelled');
    expect(b.state.status, CallUiStatus.ended, reason: 'never back to ringing');
    verifyNever(() => watch(any()));
    await b.close();
  });
}
