import 'package:dashuri_core/dashuri_core.dart';

/// Sends and checks phone sign-in codes with an external provider (Firebase
/// phone auth, docs/auth/PHONE_OTP.md). The provider proves the number with
/// an ID token that the Go API exchanges for a Supabase session.
abstract interface class PhoneOtpProvider {
  /// Texts a code to [e164Phone]. Failures use these codes:
  /// `invalid_phone` (ValidationFailure), RateLimitedFailure,
  /// `otp_provider_unavailable` (ServerFailure), NetworkFailure.
  Future<Result<void>> sendCode(String e164Phone);

  /// Checks [code] for [e164Phone] and returns the provider's ID token.
  /// Failures: BusinessRuleFailure `otp_invalid` / `otp_expired`, and the
  /// send failures above.
  Future<Result<String>> verifyCode({
    required String e164Phone,
    required String code,
  });

  /// Drops the provider's own session after the exchange (the app keeps only
  /// the Supabase session).
  Future<void> signOut();
}
