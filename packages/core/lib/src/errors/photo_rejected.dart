import 'failure.dart';

/// A photo picker refused the chosen picture. Callers show [failure].
final class PhotoRejected implements Exception {
  const PhotoRejected.aiGenerated() : code = aiGeneratedCode;

  static const aiGeneratedCode = 'ai_generated_photo';

  final String code;

  Failure get failure => BusinessRuleFailure(code: code);
}
