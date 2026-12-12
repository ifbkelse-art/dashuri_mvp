import 'package:dashuri_core/dashuri_core.dart';
import 'package:dashuri_network/dashuri_network.dart';
import 'package:supabase_flutter/supabase_flutter.dart' as sb;

import 'phone_otp_provider.dart';

/// Supabase Auth behind the [SessionGateway] contract.
///
/// Phone OTP: with [otp] and [api] (Firebase phone auth, 1 Dec 2026) the API
/// first checks the number's daily SMS allowance, [otp] sends and checks the
/// code, and the API exchanges the provider's ID token for a normal Supabase
/// session, stored with `setSession`. Without them, Supabase Auth's built-in
/// SMS is used (local `supabase start` with test OTPs).
final class SupabaseSessionGateway
    implements SessionGateway, RefreshableAccessTokenProvider {
  SupabaseSessionGateway(
    this._client, {
    ApiClient Function()? api,
    PhoneOtpProvider? otp,
  }) : _api = api,
       _otp = otp;

  final sb.SupabaseClient _client;
  final ApiClient Function()? _api;
  final PhoneOtpProvider? _otp;

  @override
  Stream<AuthSession?> watchSession() =>
      _client.auth.onAuthStateChange.map((event) => _map(event.session));

  @override
  AuthSession? get currentSession => _map(_client.auth.currentSession);

  @override
  Future<String?> accessToken() async {
    final session = _client.auth.currentSession;
    if (session == null) return null;
    if (session.isExpired) {
      final refreshed = await _client.auth.refreshSession();
      return refreshed.session?.accessToken;
    }
    return session.accessToken;
  }

  @override
  Future<String?> refreshedAccessToken() async {
    if (_client.auth.currentSession == null) return null;
    final refreshed = await _client.auth.refreshSession();
    return refreshed.session?.accessToken;
  }

  @override
  Future<Result<void>> requestPhoneOtp(String e164Phone) async {
    final api = _api;
    final otp = _otp;
    if (api == null || otp == null) {
      return _guard(() => _client.auth.signInWithOtp(phone: e164Phone));
    }
    final watch = Stopwatch()..start();
    final allowance = await api().post<void>(
      '/v1/auth/phone/allowance',
      body: {'phone': e164Phone},
      decode: (_) {},
    );
    final allowanceMs = watch.elapsedMilliseconds;
    if (allowance case Err(:final failure)) return Err(failure);
    final sent = await otp.sendCode(e164Phone);
    _sendTiming = 'al$allowanceMs.sc${watch.elapsedMilliseconds - allowanceMs}';
    return sent;
  }

  /// Sign-in step timings in milliseconds, sent as the `t` query parameter
  /// of the session exchange so Cloud Run's request log shows where sign-in
  /// time goes (`al` allowance, `sc` Firebase send, `vf` Firebase verify).
  /// Numbers only, nothing personal.
  String? _sendTiming;

  @override
  Future<Result<AuthSession>> verifyPhoneOtp({
    required String e164Phone,
    required String code,
  }) async {
    final api = _api;
    final otp = _otp;
    if (api != null && otp != null) {
      return _verifyThroughProvider(api(), otp, e164Phone, code);
    }
    final result = await _guard(
      () => _client.auth.verifyOTP(
        phone: e164Phone,
        token: code,
        type: sb.OtpType.sms,
      ),
    );
    return switch (result) {
      Success(:final value) => switch (_map(value.session)) {
        final AuthSession s => Success(s),
        null => const Err(
          UnauthenticatedFailure(message: 'No session after OTP verification'),
        ),
      },
      Err(:final failure) => Err(failure),
    };
  }

  Future<Result<AuthSession>> _verifyThroughProvider(
    ApiClient api,
    PhoneOtpProvider otp,
    String e164Phone,
    String code,
  ) async {
    final String idToken;
    final watch = Stopwatch()..start();
    switch (await otp.verifyCode(e164Phone: e164Phone, code: code)) {
      case Err(:final failure):
        return Err(failure);
      case Success(:final value):
        idToken = value;
    }
    final timing = [?_sendTiming, 'vf${watch.elapsedMilliseconds}'].join('.');
    final exchanged = await api.post<String>(
      '/v1/auth/phone/session',
      query: {'t': timing},
      body: {'id_token': idToken},
      decode: (json) =>
          (json! as Map<String, Object?>)['refresh_token']! as String,
    );
    // The provider's own session is not needed after the exchange.
    await otp.signOut();
    switch (exchanged) {
      case Err(:final failure):
        return Err(failure);
      case Success(value: final refreshToken):
        final stored = await _guard(
          () => _client.auth.setSession(refreshToken),
        );
        switch (stored) {
          case Err(:final failure):
            return Err(failure);
          case Success(:final value):
            final session = _map(value.session);
            return session == null
                ? const Err(
                    UnauthenticatedFailure(
                      message: 'No session after OTP verification',
                    ),
                  )
                : Success(session);
        }
    }
  }

  @override
  Future<Result<void>> signOut() => _guard(() => _client.auth.signOut());

  AuthSession? _map(sb.Session? s) => s == null
      ? null
      : AuthSession(
          userId: s.user.id,
          expiresAt: DateTime.fromMillisecondsSinceEpoch(
            (s.expiresAt ?? 0) * 1000,
            isUtc: true,
          ),
        );

  Future<Result<T>> _guard<T>(Future<T> Function() run) async {
    try {
      return Success(await run());
    } on sb.AuthException catch (e) {
      return Err(
        e.statusCode == '429'
            ? RateLimitedFailure(message: e.message)
            : ValidationFailure(message: e.message),
      );
    } on Exception catch (e) {
      return Err(NetworkFailure(message: '$e'));
    }
  }
}
