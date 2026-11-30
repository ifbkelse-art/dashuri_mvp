import 'package:flutter/widgets.dart';

/// Build-level capabilities that change what a screen may offer, provided
/// once at the app root from AppConfig.
///
/// [inAppPurchases]: whether this build sells Diamonds in-app (Google Play
/// Billing, plus Razorpay through Google Play's user choice billing when
/// enabled). On by default; a kill switch that hides every Buy entry point.
class AppCapabilities extends InheritedWidget {
  const AppCapabilities({
    required this.inAppPurchases,
    required super.child,
    super.key,
  });

  final bool inAppPurchases;

  /// Whether purchase entry points may be shown. Without an
  /// [AppCapabilities] ancestor (feature tests) this is true; the buy screen
  /// itself still refuses to pay when the build does not allow it.
  static bool canBuy(BuildContext context) =>
      context
          .dependOnInheritedWidgetOfExactType<AppCapabilities>()
          ?.inAppPurchases ??
      true;

  @override
  bool updateShouldNotify(AppCapabilities oldWidget) =>
      oldWidget.inAppPurchases != inAppPurchases;
}
