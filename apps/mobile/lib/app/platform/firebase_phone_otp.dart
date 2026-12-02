import 'dart:async';

import 'package:dashuri_core/dashuri_core.dart';
import 'package:dashuri_supabase/dashuri_supabase.dart';
import 'package:firebase_auth/firebase_auth.dart';

/// Firebase phone authentication as the app's [PhoneOtpProvider]
/// (docs/auth/PHONE_OTP.md). Firebase texts and checks the code; the result
/// is a Firebase ID token that the Go API exchanges for a Supabase session.
final class FirebasePhoneOtpProvider implements PhoneOtpProvider {
  FirebasePhoneOtpProvider(this._auth);

  final FirebaseAuth _auth;

  /// Per number: the last verification id and resend token from Firebase,
  /// and a credential Android may have verified automatically.
  final Map<String, _Pending> _pending = {};

  @override
  Future<Result<void>> sendCode(String e164Phone) {
    final done = Completer<Result<void>>();
    final previous = _pending[e164Phone];
    final pending = _Pending();
    _pending[e164Phone] = pending;

    void finish(Result<void> r) {
      if (!done.isCompleted) done.complete(r);
    }

    unawaited(
      _auth
          .verifyPhoneNumber(
            phoneNumber: e164Phone,
            forceResendingToken: previous?.resendToken,
            timeout: const Duration(seconds: 60),
            verificationCompleted: (credential) {
              // Android read the SMS (or verified the number) by itself.
              pending.autoCredential = credential;
              finish(const Success(null));
            },
            verificationFailed: (e) => finish(Err(_failure(e))),
            codeSent: (verificationId, resendToken) {
              pending
                ..verificationId = verificationId
                ..resendToken = resendToken;
              finish(const Success(null));
            },
            codeAutoRetrievalTimeout: (verificationId) {
              pending.verificationId ??= verificationId;
            },
          )
          .catchError((Object e) => finish(Err(_failure(e)))),
    );
    return done.future.timeout(
      const Duration(seconds: 90),
      onTimeout: () => const Err(
        ServerFailure(
          code: 'otp_provider_unavailable',
          message: 'Firebase did not answer',
        ),
      ),
    );
  }

  @override
  Future<Result<String>> verifyCode({
    required String e164Phone,
    required String code,
  }) async {
    final pending = _pending[e164Phone];
    final PhoneAuthCredential credential;
    if (pending?.verificationId case final String id) {
      credential = PhoneAuthProvider.credential(
        verificationId: id,
        smsCode: code,
      );
    } else if (pending?.autoCredential case final PhoneAuthCredential auto) {
      credential = auto;
    } else {
      return const Err(
        BusinessRuleFailure(code: 'otp_expired', message: 'No code was sent'),
      );
    }
    try {
      final result = await _auth.signInWithCredential(credential);
      // Just signed in, so the cached token is fresh: no forced refresh
      // (that was one more round trip on every sign-in).
      final token = await result.user?.getIdToken();
      if (token == null) {
        return const Err(
          ServerFailure(
            code: 'otp_provider_unavailable',
            message: 'No Firebase ID token',
          ),
        );
      }
      _pending.remove(e164Phone);
      return Success(token);
    } on Object catch (e) {
      return Err(_failure(e));
    }
  }

  @override
  Future<void> signOut() async {
    try {
      await _auth.signOut();
    } on Object {
      // Nothing to clean up if Firebase has no session.
    }
  }

  static Failure _failure(Object e) {
    if (e is! FirebaseAuthException) {
      return UnexpectedFailure(message: '$e');
    }
    return switch (e.code) {
      'invalid-verification-code' => BusinessRuleFailure(
        code: 'otp_invalid',
        message: e.message,
      ),
      'session-expired' || 'code-expired' || 'invalid-verification-id' =>
        BusinessRuleFailure(code: 'otp_expired', message: e.message),
      'invalid-phone-number' => const ValidationFailure(
        fieldErrors: {'phone': 'invalid_phone'},
      ),
      'too-many-requests' ||
      'quota-exceeded' => RateLimitedFailure(message: e.message),
      'network-request-failed' => NetworkFailure(message: e.message),
      _ => ServerFailure(
        code: 'otp_provider_unavailable',
        message: '${e.code}: ${e.message}',
      ),
    };
  }
}

final class _Pending {
  String? verificationId;
  int? resendToken;
  PhoneAuthCredential? autoCredential;
}
