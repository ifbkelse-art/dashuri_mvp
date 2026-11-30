/// Payment providers for Diamonds (Approach B, 30 Nov 2026):
/// - [googlePlay]: Google Play Billing.
/// - [razorpay]: the alternative billing system under Google Play's user
///   choice billing program (India). In the Android app it is reachable ONLY
///   through Google Play's own choice screen; the app never offers it directly.
enum PaymentRail {
  googlePlay('google_play'),
  razorpay('razorpay');

  const PaymentRail(this.wire);

  /// Value used by the API (`rails` array).
  final String wire;

  static PaymentRail? fromWire(String value) {
    for (final r in values) {
      if (r.wire == value) return r;
    }
    return null;
  }
}
