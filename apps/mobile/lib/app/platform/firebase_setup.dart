import 'package:dashuri_core/dashuri_core.dart';
import 'package:firebase_auth/firebase_auth.dart';
import 'package:firebase_core/firebase_core.dart';

import 'firebase_phone_otp.dart';

/// Starts Firebase when the build has Firebase settings (DASHURI_FIREBASE_*).
/// Returns null otherwise: the app then keeps Supabase Auth's built-in SMS
/// and has no push notifications.
Future<FirebaseApp?> initFirebase(FirebaseConfig? c) async {
  if (c == null) return null;
  if (Firebase.apps.isNotEmpty) return Firebase.app();
  return Firebase.initializeApp(
    options: FirebaseOptions(
      apiKey: c.apiKey,
      appId: c.appId,
      projectId: c.projectId,
      messagingSenderId: c.messagingSenderId,
    ),
  );
}

/// Firebase phone sign-in, or null without Firebase settings.
FirebasePhoneOtpProvider? firebasePhoneOtp(FirebaseApp? app) => app == null
    ? null
    : FirebasePhoneOtpProvider(FirebaseAuth.instanceFor(app: app));
