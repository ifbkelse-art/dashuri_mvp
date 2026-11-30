import 'package:dashuri_core/dashuri_core.dart';
import 'package:firebase_auth/firebase_auth.dart';
import 'package:firebase_core/firebase_core.dart';

import 'firebase_phone_otp.dart';

/// Starts Firebase for phone sign-in when the build has Firebase settings
/// (DASHURI_FIREBASE_*). Returns null otherwise, and the app keeps Supabase
/// Auth's built-in SMS.
Future<FirebasePhoneOtpProvider?> firebasePhoneOtp(FirebaseConfig? c) async {
  if (c == null) return null;
  final app = Firebase.apps.isNotEmpty
      ? Firebase.app()
      : await Firebase.initializeApp(
          options: FirebaseOptions(
            apiKey: c.apiKey,
            appId: c.appId,
            projectId: c.projectId,
            messagingSenderId: c.messagingSenderId,
          ),
        );
  return FirebasePhoneOtpProvider(FirebaseAuth.instanceFor(app: app));
}
