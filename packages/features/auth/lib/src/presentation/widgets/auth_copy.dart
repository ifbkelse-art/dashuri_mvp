import 'package:dashuri_core/dashuri_core.dart';

/// Plain-language copy for sign-in failures (A03–A06). Never blames the user.
String signInFailureMessage(
  Failure failure, {
  required bool otpStep,
}) => switch (failure) {
  ValidationFailure(:final fieldErrors)
      when fieldErrors['phone'] == 'invalid_phone' =>
    'Enter a valid 10-digit Indian mobile number.',
  ValidationFailure(:final fieldErrors) when fieldErrors['code'] != null =>
    'Enter the 6-digit code from the SMS.',
  ValidationFailure() || UnauthenticatedFailure() when otpStep =>
    "That code didn't match or has expired.",
  ValidationFailure() =>
    "We couldn't send a code to that number. Check it and try again.",
  RateLimitedFailure(code: 'otp_daily_limit') =>
    "This number has used today's sign-in codes. Please try again tomorrow.",
  BusinessRuleFailure(code: 'otp_invalid') =>
    "That code isn't correct. Check the SMS and try again.",
  BusinessRuleFailure(code: 'otp_expired') =>
    'This code has expired. Tap Resend to get a new one.',
  ServerFailure(code: 'otp_provider_unavailable') =>
    "We couldn't reach the SMS service. Try again in a minute.",
  ForbiddenFailure(code: 'account_banned') =>
    'This account has been banned. Contact support if you think this is a mistake.',
  RateLimitedFailure() =>
    'Too many attempts. Please wait a few minutes before trying again.',
  _ => failureMessage(failure),
};
