import 'package:equatable/equatable.dart';

enum AppEnvironment { development, staging, production }

/// Runtime configuration, read once at startup from `--dart-define-from-file`.
///
/// Contains only values that are safe inside a mobile binary. The Supabase
/// service-role key, Play service-account credentials and payout keys must
/// never appear here.
final class AppConfig extends Equatable {
  const AppConfig({
    required this.environment,
    required this.apiBaseUrl,
    required this.supabaseUrl,
    required this.supabasePublishableKey,
    this.supportEmail = '',
    this.inAppPurchasesEnabled = true,
    this.userChoiceBillingEnabled = false,
    this.reelsEnabled = false,
    this.inCallChatEnabled = false,
    this.giftsEnabled = false,
    this.arrivalPhotosEnabled = false,
    this.payoutsEnabled = false,
    this.firebase,
  });

  /// Reads `--dart-define` values. Missing values are empty strings;
  /// [validate] reports them at bootstrap.
  factory AppConfig.fromEnvironment() => AppConfig(
    environment: AppEnvironment.values.byName(
      const String.fromEnvironment('DASHURI_ENV', defaultValue: 'development'),
    ),
    apiBaseUrl: Uri.parse(const String.fromEnvironment('DASHURI_API_BASE_URL')),
    supabaseUrl: Uri.parse(
      const String.fromEnvironment('DASHURI_SUPABASE_URL'),
    ),
    supabasePublishableKey: const String.fromEnvironment(
      'DASHURI_SUPABASE_PUBLISHABLE_KEY',
    ),
    supportEmail: const String.fromEnvironment('DASHURI_SUPPORT_EMAIL'),
    inAppPurchasesEnabled: const bool.fromEnvironment(
      'DASHURI_IN_APP_PURCHASES',
      defaultValue: true,
    ),
    userChoiceBillingEnabled: const bool.fromEnvironment(
      'DASHURI_USER_CHOICE_BILLING',
    ),
    reelsEnabled: const bool.fromEnvironment('DASHURI_REELS_ENABLED'),
    inCallChatEnabled: const bool.fromEnvironment(
      'DASHURI_IN_CALL_CHAT_ENABLED',
    ),
    giftsEnabled: const bool.fromEnvironment('DASHURI_GIFTS_ENABLED'),
    arrivalPhotosEnabled: const bool.fromEnvironment(
      'DASHURI_ARRIVAL_PHOTOS_ENABLED',
    ),
    payoutsEnabled: const bool.fromEnvironment('DASHURI_PAYOUTS_ENABLED'),
    firebase: FirebaseConfig.fromValues(
      apiKey: const String.fromEnvironment('DASHURI_FIREBASE_API_KEY'),
      appId: const String.fromEnvironment('DASHURI_FIREBASE_APP_ID'),
      projectId: const String.fromEnvironment('DASHURI_FIREBASE_PROJECT_ID'),
      messagingSenderId: const String.fromEnvironment(
        'DASHURI_FIREBASE_MESSAGING_SENDER_ID',
      ),
    ),
  );

  final AppEnvironment environment;

  /// Go API base, e.g. https://api.example.com (versioned paths start with /v1).
  final Uri apiBaseUrl;
  final Uri supabaseUrl;

  /// Supabase publishable (anon) key. Safe for clients; RLS protects data.
  final String supabasePublishableKey;

  /// Support contact shown in Help & support (D-22). Optional; empty when
  /// not configured, in which case the app says so instead of guessing.
  final String supportEmail;

  /// Diamond purchases in the app (Google Play Billing). On by default; a
  /// kill switch that hides every Buy entry point when off.
  final bool inAppPurchasesEnabled;

  /// Google Play user choice billing (India): Google Play shows its choice
  /// screen and Razorpay is the alternative billing system. OFF by default;
  /// turn on only after Play Console enrollment is complete
  /// (docs/payments/GOOGLE_PLAY_CONSOLE_MIGRATION_CHECKLIST.md). The server
  /// must also run with PLAY_ALT_BILLING_ENABLED.
  final bool userChoiceBillingEnabled;

  /// EXPERIMENT — shows the Reels tab (docs/reels). Off by default; when
  /// off, no Reels route or tab is registered at all.
  final bool reelsEnabled;

  /// EXPERIMENT — chat panel inside video calls (docs/chat). Off by default:
  /// the call screen then has no chat control.
  final bool inCallChatEnabled;

  /// Virtual gifts during calls (docs/gifts). Off by default: no Gift
  /// control, no gift history. Needs the backend GIFTS_ENABLED.
  final bool giftsEnabled;

  /// Optional arrival photo when going online (docs/host). Off by default:
  /// Host Home skips the photo step. Needs ARRIVAL_PHOTOS_ENABLED.
  final bool arrivalPhotosEnabled;

  /// Host withdrawals are open. Off by default (payouts are off on the
  /// server too): the app then says so up front instead of offering a
  /// Withdraw button that the server refuses. The server stays the
  /// authority (PAYOUTS_ENABLED); turn both on together.
  final bool payoutsEnabled;

  /// Firebase app settings for phone sign-in (docs/auth/PHONE_OTP.md). When
  /// set, sign-in codes are sent by Firebase and the Go API exchanges the
  /// result for a Supabase session; when null, Supabase Auth's built-in SMS
  /// is used (local `supabase start`). These values are public identifiers.
  final FirebaseConfig? firebase;

  /// Names of missing required values; empty when the config is usable.
  List<String> validate() => [
    if (apiBaseUrl.toString().isEmpty) 'DASHURI_API_BASE_URL',
    if (supabaseUrl.toString().isEmpty) 'DASHURI_SUPABASE_URL',
    if (supabasePublishableKey.isEmpty) 'DASHURI_SUPABASE_PUBLISHABLE_KEY',
  ];

  @override
  List<Object?> get props => [
    environment,
    apiBaseUrl,
    supabaseUrl,
    supabasePublishableKey,
    supportEmail,
    inAppPurchasesEnabled,
    userChoiceBillingEnabled,
    reelsEnabled,
    inCallChatEnabled,
    giftsEnabled,
    arrivalPhotosEnabled,
    payoutsEnabled,
    firebase,
  ];
}

/// Firebase app identifiers (from the Firebase console's Android or web app
/// settings). Not secrets: they ship in every Firebase app.
final class FirebaseConfig extends Equatable {
  const FirebaseConfig({
    required this.apiKey,
    required this.appId,
    required this.projectId,
    required this.messagingSenderId,
  });

  /// Null unless every value is present.
  static FirebaseConfig? fromValues({
    required String apiKey,
    required String appId,
    required String projectId,
    required String messagingSenderId,
  }) => [apiKey, appId, projectId, messagingSenderId].any((v) => v.isEmpty)
      ? null
      : FirebaseConfig(
          apiKey: apiKey,
          appId: appId,
          projectId: projectId,
          messagingSenderId: messagingSenderId,
        );

  final String apiKey;
  final String appId;
  final String projectId;
  final String messagingSenderId;

  @override
  List<Object?> get props => [apiKey, appId, projectId, messagingSenderId];
}
