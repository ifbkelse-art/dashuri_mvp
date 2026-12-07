import 'package:equatable/equatable.dart';

/// The host's payout method as the server shows it (masked). Payouts go to a
/// UPI id or bank account in the host's own name (docs/payments/MANUAL_PAYOUTS.md).
final class PayoutMethod extends Equatable {
  const PayoutMethod({
    required this.method,
    required this.holderName,
    required this.verified,
    required this.nameReview,
    this.vpaMasked,
    this.accountLast4,
  });

  /// `vpa` (UPI id) or `bank_account`.
  final String method;
  final String holderName;

  /// Masked UPI id, e.g. `ri****@oksbi`.
  final String? vpaMasked;
  final String? accountLast4;

  /// Finance has checked the name and the method can receive payouts.
  final bool verified;

  /// `pending` | `approved` | `rejected`.
  final String nameReview;

  bool get rejected => nameReview == 'rejected';

  String get display => method == 'vpa'
      ? 'UPI ${vpaMasked ?? ''}'.trim()
      : 'Bank account ending ${accountLast4 ?? '····'}';

  @override
  List<Object?> get props => [
    method,
    holderName,
    vpaMasked,
    accountLast4,
    verified,
    nameReview,
  ];
}

/// Client-side checks matching the server (payouts/service.go).
abstract final class PayoutMethodRules {
  static final _vpa = RegExp(r'^[a-zA-Z0-9.\-_]{2,256}@[a-zA-Z]{2,64}$');
  static final _name = RegExp(r"^[A-Za-z][A-Za-z .'\-]{1,99}$");

  static String normalizeVpa(String v) => v.trim().toLowerCase();
  static String normalizeName(String v) =>
      v.trim().split(RegExp(r'\s+')).where((p) => p.isNotEmpty).join(' ');

  static bool validVpa(String v) => _vpa.hasMatch(normalizeVpa(v));
  static bool validName(String v) => _name.hasMatch(normalizeName(v));

  static final _account = RegExp(r'^[0-9]{9,18}$');
  static final _ifsc = RegExp(r'^[A-Z]{4}0[A-Z0-9]{6}$');
  static String normalizeAccount(String v) => v.replaceAll(' ', '').trim();
  static String normalizeIfsc(String v) => v.trim().toUpperCase();
  static bool validAccount(String v) => _account.hasMatch(normalizeAccount(v));
  static bool validIfsc(String v) => _ifsc.hasMatch(normalizeIfsc(v));
}
