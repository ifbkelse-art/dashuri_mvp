import 'package:equatable/equatable.dart';

/// GET /v1/host/earnings. Bean amounts are server-computed; the client only
/// displays them.
final class HostEarnings extends Equatable {
  const HostEarnings({
    required this.beansOnHold,
    required this.beansAvailable,
    required this.beansPendingPayout,
    required this.availableInrPaise,
    required this.nextPayoutDate,
    this.payoutFeeBps = 0,
  });

  final int beansOnHold;
  final int beansAvailable;
  final int beansPendingPayout;

  /// Server-computed ₹ value of [beansAvailable], in paise.
  final int availableInrPaise;
  final DateTime? nextPayoutDate;

  /// Processing fee on withdrawals in basis points (500 = 5%), from the
  /// server. 0 when the server does not send it.
  final int payoutFeeBps;

  /// Fee on a withdrawal of [paise], rounded down like the server does.
  int feeForPaise(int paise) => paise * payoutFeeBps ~/ 10000;

  /// Held + available (Beans pending payout have left the balance).
  int get balanceBeans => beansOnHold + beansAvailable;

  bool get canWithdraw => beansAvailable >= BeanRules.minWithdrawalBeans;

  @override
  List<Object?> get props => [
    beansOnHold,
    beansAvailable,
    beansPendingPayout,
    availableInrPaise,
    nextPayoutDate,
    payoutFeeBps,
  ];
}

/// Confirmed Bean rules (host agreement H06, ledger design). Display only:
/// every value-moving calculation happens on the server.
abstract final class BeanRules {
  /// 200 Beans = ₹1, so 1 Bean = 0.5 paise.
  static const beansPerRupee = 200;

  /// ₹500 minimum withdrawal.
  static const minWithdrawalBeans = 100000;

  /// 1 Diamond spent = 0.6 Beans earned: 5 Diamonds = 3 Beans (Economy V2).
  static const diamondsPerConversion = 5;
  static const beansPerConversion = 3;

  /// Beans become withdrawable 7 days after they are earned.
  static const holdDays = 7;

  /// Call price by level, Diamonds per minute: L1 to L5; every level above
  /// 5 pays the last one. The server sets each host's price.
  static const levelPrices = [600, 900, 1200, 1800, 2400];

  /// Approximate ₹ value of [beans] in paise (Beans ÷ 2).
  static int beansToPaise(int beans) => beans ~/ 2;

  /// Beans earned per minute at [diamondsPerMinute].
  static int beansPerMinute(int diamondsPerMinute) =>
      diamondsPerMinute * beansPerConversion ~/ diamondsPerConversion;
}
