import 'dart:async';

import 'package:bloc/bloc.dart';
import 'package:dashuri_core/dashuri_core.dart';
import 'package:equatable/equatable.dart';

import '../domain/entities/call_event.dart';
import '../domain/entities/call_session.dart';
import '../domain/entities/media_event.dart';
import '../domain/ports/call_hold_notice.dart';
import '../domain/ports/video_engine.dart';
import '../domain/usecases/accept_call.dart';
import '../domain/usecases/decline_call.dart';
import '../domain/usecases/end_call.dart';
import '../domain/usecases/get_call.dart';
import '../domain/usecases/get_call_credentials.dart';
import '../domain/usecases/request_call.dart';
import '../domain/usecases/send_call_presence.dart';
import '../domain/usecases/watch_call.dart';
import 'moderation_frame_scheduler.dart';

part 'call_event_bloc.dart';
part 'call_state.dart';

/// Orchestrates one call on the device: API lifecycle + media engine +
/// server events. It never counts billable time; it displays the server's
/// `billedSeconds`/`diamondsCharged` from `CallUpdated` events.
// Not final: page tests mock it.
class CallBloc extends Bloc<CallBlocEvent, CallState> {
  CallBloc({
    required RequestCall requestCall,
    required AcceptCall acceptCall,
    required DeclineCall declineCall,
    required EndCall endCall,
    required GetCallCredentials getCredentials,
    required WatchCall watchCall,
    required VideoEngine engine,
    GetCall? getCall,
    ModerationFrameScheduler? moderation,
    SendCallPresence? sendPresence,
    CallHoldNotice? holdNotice,
    Duration presenceInterval = const Duration(seconds: 5),
    Duration refreshInterval = const Duration(seconds: 5),
    Duration liveRefreshInterval = const Duration(seconds: 15),
    List<Duration> endRetryDelays = defaultEndRetryDelays,
  }) : _requestCall = requestCall,
       _acceptCall = acceptCall,
       _declineCall = declineCall,
       _endCall = endCall,
       _getCredentials = getCredentials,
       _watchCall = watchCall,
       _engine = engine,
       _getCall = getCall,
       _moderation = moderation,
       _sendPresence = sendPresence,
       _holdNotice = holdNotice,
       _presenceInterval = presenceInterval,
       _refreshInterval = refreshInterval,
       _liveRefreshInterval = liveRefreshInterval,
       _endRetryDelays = endRetryDelays,
       super(const CallState()) {
    on<CallOutgoingRequested>(_onOutgoing);
    on<CallAttachRequested>(_onAttach);
    on<CallIncomingAccepted>(_onAccepted);
    on<CallIncomingDeclined>(_onDeclined);
    on<CallEndRequested>(_onEnd);
    on<CallServerEventReceived>(_onServerEvent);
    on<CallMediaEventReceived>(_onMediaEvent);
    on<CallMicrophoneToggled>(_onMic);
    on<CallCameraToggled>(_onCamera);
    on<CallAppLifecycleChanged>(_onLifecycle);
    on<CallRefreshTicked>(_onRefresh);
  }

  final RequestCall _requestCall;
  final AcceptCall _acceptCall;
  final DeclineCall _declineCall;
  final EndCall _endCall;
  final GetCallCredentials _getCredentials;
  final WatchCall _watchCall;
  final VideoEngine _engine;
  final GetCall? _getCall;
  final ModerationFrameScheduler? _moderation;
  final SendCallPresence? _sendPresence;
  final CallHoldNotice? _holdNotice;
  final Duration _presenceInterval;
  final Duration _refreshInterval;

  /// Safety re-read of the call while it is live. Realtime messages sent
  /// while this phone was briefly offline are lost, so a missed "ended"
  /// left the call screen frozen on a call the server had already ended.
  final Duration _liveRefreshInterval;
  Duration? _refreshEvery;

  /// Set when the person cancels before the server has returned the call.
  String? _cancelReason;
  final List<Duration> _endRetryDelays;
  StreamSubscription<CallEvent>? _serverSub;
  StreamSubscription<MediaEvent>? _mediaSub;
  Timer? _refreshTimer;
  Timer? _presenceTimer;
  bool _foreground = true;
  bool _joining = false;

  /// Waits before each retry of a failed end request (after the first try).
  /// The request carries one idempotency key, so a retry never ends twice.
  static const defaultEndRetryDelays = [
    Duration(seconds: 1),
    Duration(seconds: 2),
    Duration(seconds: 4),
    Duration(seconds: 8),
    Duration(seconds: 15),
    Duration(seconds: 30),
    Duration(seconds: 30),
    Duration(seconds: 30),
  ];

  /// One key for the "call this host" intent and one for "end this call".
  final IdempotencyKey _requestKey = IdempotencyKey.generate();
  final IdempotencyKey _endKey = IdempotencyKey.generate();

  Future<void> _onOutgoing(
    CallOutgoingRequested e,
    Emitter<CallState> emit,
  ) async {
    emit(state.copyWith(status: CallUiStatus.requesting));
    final result = await _requestCall((
      hostUserId: e.hostUserId,
      idempotencyKey: _requestKey,
    ));
    final cancelled = _cancelReason;
    if (cancelled != null) {
      // Cancelled while the request was in flight: end the call the server
      // just created, so the host's phone stops ringing at once.
      if (result case Success(:final value)) {
        await _sendEnd(value.callId, cancelled);
      }
      return;
    }
    switch (result) {
      case Success(:final value):
        emit(state.copyWith(status: CallUiStatus.ringing, session: value));
        _listen(value.callId);
      case Err(:final failure):
        emit(state.copyWith(status: CallUiStatus.failed, failure: failure));
    }
  }

  /// POST /end once, then keeps retrying in the background if offline.
  Future<void> _sendEnd(String callId, String reason) async {
    final result = await _endCall((
      callId: callId,
      reason: reason,
      idempotencyKey: _endKey,
    ));
    if (result case Err(:final failure) when _retryable(failure)) {
      unawaited(_retryEndInBackground(callId, reason, _endKey));
    }
  }

  Future<void> _onAttach(CallAttachRequested e, Emitter<CallState> emit) async {
    final getCall = _getCall;
    if (getCall == null) return;
    emit(
      state.copyWith(
        status: e.incoming ? CallUiStatus.incoming : CallUiStatus.requesting,
      ),
    );
    final result = await getCall(e.callId);
    switch (result) {
      case Err(:final failure):
        emit(state.copyWith(status: CallUiStatus.failed, failure: failure));
      case Success(:final value):
        _listen(value.callId);
        await _apply(value, emit);
        // A receiver who accepted elsewhere, or a caller arriving late,
        // joins media as soon as the server says the call is accepted.
        if (!state.mediaJoined &&
            const {
              CallPhase.accepted,
              CallPhase.connecting,
              CallPhase.active,
              CallPhase.paused,
            }.contains(value.phase)) {
          await _joinMedia(value.callId, emit);
        }
    }
  }

  Future<void> _onAccepted(
    CallIncomingAccepted e,
    Emitter<CallState> emit,
  ) async {
    emit(state.copyWith(status: CallUiStatus.connecting));
    final result = await _acceptCall(e.callId);
    switch (result) {
      case Success(:final value):
        emit(state.copyWith(session: value));
        _listen(value.callId);
        await _joinMedia(value.callId, emit);
      case Err(:final failure):
        emit(state.copyWith(status: CallUiStatus.failed, failure: failure));
    }
  }

  Future<void> _onDeclined(
    CallIncomingDeclined e,
    Emitter<CallState> emit,
  ) async {
    _stopBackground();
    final result = await _declineCall(e.callId);
    emit(
      state.copyWith(
        status: CallUiStatus.ended,
        session: result is Success<CallSession> ? result.value : null,
        requestedEndReason: 'declined',
      ),
    );
  }

  Future<void> _onEnd(CallEndRequested e, Emitter<CallState> emit) async {
    if (state.status == CallUiStatus.ending ||
        state.status == CallUiStatus.ended) {
      return;
    }
    final callId = state.session?.callId;
    _stopBackground();
    if (callId == null) {
      _cancelReason = e.reason;
      await _engine.leave();
      return emit(
        state.copyWith(
          status: CallUiStatus.ended,
          requestedEndReason: e.reason,
        ),
      );
    }
    emit(
      state.copyWith(status: CallUiStatus.ending, requestedEndReason: e.reason),
    );
    // Tell the server first and leave media alongside. Leaving first lost
    // the end request after a Wi-Fi switch (QA 2 Dec 2026): the other person
    // then waited on a paused call until the 90 s timeout.
    final leaving = _leaveQuietly();
    final key = _endKey;
    final result = await _endCall((
      callId: callId,
      reason: e.reason,
      idempotencyKey: key,
    ));
    await leaving;
    switch (result) {
      case Success(:final value):
        emit(state.copyWith(status: CallUiStatus.ended, session: value));
      case Err(:final failure) when _retryable(failure):
        // Offline (e.g. Wi-Fi off): the call is over for this person now.
        // Keep sending the end in the background, so it reaches the server
        // as soon as the network is back and the other side stops waiting.
        emit(state.copyWith(status: CallUiStatus.ended));
        unawaited(_retryEndInBackground(callId, e.reason, key));
      case Err(:final failure):
        emit(state.copyWith(status: CallUiStatus.ended, failure: failure));
    }
  }

  /// Retries POST /end with the same idempotency key (never ends twice). It
  /// outlives the call screen on purpose and touches no state.
  Future<void> _retryEndInBackground(
    String callId,
    String reason,
    IdempotencyKey key,
  ) async {
    for (final delay in _endRetryDelays) {
      await Future<void>.delayed(delay);
      final result = await _endCall((
        callId: callId,
        reason: reason,
        idempotencyKey: key,
      ));
      if (result case Err(:final failure) when _retryable(failure)) continue;
      return;
    }
  }

  static bool _retryable(Failure f) =>
      f is NetworkFailure || f is ServerFailure || f is UnexpectedFailure;

  /// Leaves media without letting a hung or failing leave block the end.
  Future<void> _leaveQuietly() async {
    try {
      await _engine.leave().timeout(const Duration(seconds: 5));
    } on Object {
      // The engine is also left on close; nothing else to do here.
    }
  }

  Future<void> _onServerEvent(
    CallServerEventReceived e,
    Emitter<CallState> emit,
  ) async {
    if (state.status == CallUiStatus.ended) return;
    switch (e.event) {
      // After a local failure (e.g. camera/microphone could not join), stay
      // on the failure screen — it offers "End call" — until the server
      // reports a terminal phase. Re-applying a waiting snapshot would flip
      // the UI back to "Connecting…" and silently retry the join forever.
      case CallUpdated(:final session)
          when state.status == CallUiStatus.failed && !session.phase.isTerminal:
        emit(
          state.copyWith(
            session: session.withPeerFrom(state.session),
            failure: state.failure, // copyWith clears it otherwise
          ),
        );
      case CallUpdated(:final session):
        await _apply(session, emit);
        // Caller joins media once the receiver has accepted.
        if (session.role == CallRole.caller &&
            (session.phase == CallPhase.accepted ||
                session.phase == CallPhase.connecting) &&
            !state.mediaJoined) {
          await _joinMedia(session.callId, emit);
        }
      case CallLowBalance(:final secondsRemaining):
        emit(state.copyWith(lowBalanceSecondsRemaining: secondsRemaining));
      case CallModerationEnded():
        emit(state.copyWith(endedByModeration: true));
    }
  }

  Future<void> _onRefresh(CallRefreshTicked e, Emitter<CallState> emit) async {
    final callId = state.session?.callId;
    final getCall = _getCall;
    if (callId == null || getCall == null) return;
    final result = await getCall(callId);
    if (result case Success(:final value)) {
      // A re-read can return after a newer realtime update: never step the
      // billed time back on a live call (a terminal answer always applies).
      final shown = state.session;
      if (!value.phase.isTerminal &&
          shown != null &&
          value.billedSeconds < shown.billedSeconds) {
        return;
      }
      add(CallServerEventReceived(CallUpdated(value)));
    }
  }

  /// Applies a server snapshot: status, moderation window, polling, media.
  Future<void> _apply(CallSession incoming, Emitter<CallState> emit) async {
    final session = incoming.withPeerFrom(state.session);
    final status = switch (session.phase) {
      CallPhase.requested || CallPhase.ringing =>
        session.role == CallRole.receiver
            ? CallUiStatus.incoming
            : CallUiStatus.ringing,
      CallPhase.accepted || CallPhase.connecting => CallUiStatus.connecting,
      CallPhase.active => CallUiStatus.active,
      CallPhase.paused => CallUiStatus.paused,
      CallPhase.ending => CallUiStatus.ending,
      CallPhase.ended ||
      CallPhase.declined ||
      CallPhase.missed ||
      CallPhase.failed => CallUiStatus.ended,
    };
    emit(state.copyWith(status: status, session: session));
    final window = session.moderationWindowEndsAt;
    if (status == CallUiStatus.active && window != null) {
      _moderation?.start(callId: session.callId, windowEndsAt: window);
    }
    _setRefresh(switch (status) {
      CallUiStatus.ringing ||
      CallUiStatus.incoming ||
      CallUiStatus.connecting => _refreshInterval,
      CallUiStatus.active ||
      CallUiStatus.paused ||
      CallUiStatus.ending => _liveRefreshInterval,
      _ => null,
    });
    if (status == CallUiStatus.ended) {
      _stopBackground();
      await _engine.leave();
    }
  }

  /// Re-reads the call every [every] (null stops it).
  void _setRefresh(Duration? every) {
    if (every == _refreshEvery) return;
    _refreshTimer?.cancel();
    _refreshEvery = every;
    _refreshTimer = every == null
        ? null
        : Timer.periodic(every, (_) => add(const CallRefreshTicked()));
  }

  void _onMediaEvent(CallMediaEventReceived e, Emitter<CallState> emit) {
    // The video service dropped this phone or the other person: ask the
    // server at once whether the call is over instead of waiting for a
    // realtime message that may never come.
    if ((e.event == MediaEvent.left || e.event == MediaEvent.remoteLeft) &&
        state.status != CallUiStatus.ended) {
      add(const CallRefreshTicked());
    }
    final reconnecting = switch (e.event) {
      MediaEvent.connectionLost => true,
      MediaEvent.connectionRestored => false,
      _ => null,
    };
    if (reconnecting != null) emit(state.copyWith(reconnecting: reconnecting));
  }

  Future<void> _onMic(CallMicrophoneToggled e, Emitter<CallState> emit) async {
    final on = !state.microphoneOn;
    await _engine.setMicrophoneEnabled(enabled: on);
    emit(state.copyWith(microphoneOn: on));
  }

  Future<void> _onCamera(CallCameraToggled e, Emitter<CallState> emit) async {
    final on = !state.cameraOn;
    await _engine.setCameraEnabled(enabled: on);
    emit(state.copyWith(cameraOn: on));
    unawaited(_checkIn());
  }

  /// How long the app may stay in the background during a live call before
  /// the server ends it (calls.AwayTimeout on the server, checklist #27).
  static const awayTimeout = Duration(seconds: 45);

  /// Checklist #27 (founder, 3 Dec 2026): leaving the app during a live call
  /// puts it on hold. The microphone is muted and the camera stopped (the
  /// other person sees a frozen picture), the server is told at once (billing
  /// pauses), and a notification shows the call until [awayTimeout], when
  /// the server ends and settles the call. Back in the app, the microphone
  /// and camera return to what the person had chosen.
  Future<void> _onLifecycle(
    CallAppLifecycleChanged e,
    Emitter<CallState> emit,
  ) async {
    if (_foreground == e.foreground) return;
    _foreground = e.foreground;
    final live = _presenceTimer != null;
    if (!live) return;
    if (!e.foreground) {
      unawaited(_checkIn());
      await _media(microphone: false, camera: false);
      unawaited(
        _quietly(
          _holdNotice?.show(
            peerName: state.session?.peerName ?? '',
            timeout: awayTimeout,
          ),
        ),
      );
    } else {
      unawaited(_quietly(_holdNotice?.cancel()));
      await _media(microphone: state.microphoneOn, camera: state.cameraOn);
      unawaited(_checkIn());
    }
  }

  Future<void> _media({required bool microphone, required bool camera}) async {
    await _quietly(_engine.setMicrophoneEnabled(enabled: microphone));
    await _quietly(_engine.setCameraEnabled(enabled: camera));
  }

  static Future<void> _quietly(Future<void>? f) async {
    try {
      await f;
    } on Object {
      // Best effort: the server enforces the hold either way.
    }
  }

  /// Starts the billing check-ins once this device is in the call's media.
  void _startPresence() {
    if (_sendPresence == null || _presenceTimer != null) return;
    _presenceTimer = Timer.periodic(_presenceInterval, (_) => _checkIn());
    unawaited(_checkIn());
  }

  /// POST /presence: still here, camera on only in the foreground with the
  /// camera enabled. Stops once the server says the call is over.
  Future<void> _checkIn() async {
    final send = _sendPresence;
    final callId = state.session?.callId;
    if (send == null || callId == null || isClosed || _presenceTimer == null) {
      return;
    }
    final result = await send((
      callId: callId,
      videoOn: _foreground && state.cameraOn,
      away: !_foreground,
    ));
    if (result case Err(
      :final failure,
    ) when failure.code == 'call_not_live' || failure is NotFoundFailure) {
      _presenceTimer?.cancel();
      _presenceTimer = null;
      // The server has ended the call: show it now (the realtime "ended"
      // may have been missed).
      if (!isClosed) add(const CallRefreshTicked());
    }
  }

  Future<void> _joinMedia(String callId, Emitter<CallState> emit) async {
    if (_joining || state.mediaJoined) return;
    _joining = true;
    try {
      final creds = await _getCredentials(callId);
      switch (creds) {
        case Err(:final failure):
          emit(state.copyWith(status: CallUiStatus.failed, failure: failure));
        case Success(:final value):
          _mediaSub ??= _engine.events().listen(
            (m) => add(CallMediaEventReceived(m)),
          );
          final joined = await _engine.join(value);
          if (joined is Success) _startPresence();
          emit(switch (joined) {
            Success() => state.copyWith(mediaJoined: true),
            Err(:final failure) => state.copyWith(
              status: CallUiStatus.failed,
              failure: failure,
            ),
          });
      }
    } finally {
      _joining = false;
    }
  }

  void _listen(String callId) {
    _serverSub ??= _watchCall(
      callId,
    ).listen((ev) => add(CallServerEventReceived(ev)));
  }

  void _stopBackground() {
    _moderation?.stop();
    if (_presenceTimer != null && !_foreground) {
      unawaited(_quietly(_holdNotice?.cancel()));
    }
    _presenceTimer?.cancel();
    _presenceTimer = null;
    _refreshTimer?.cancel();
    _refreshTimer = null;
    _refreshEvery = null;
  }

  @override
  Future<void> close() async {
    _stopBackground();
    await _serverSub?.cancel();
    await _mediaSub?.cancel();
    await _engine.leave();
    return super.close();
  }
}
