import 'package:equatable/equatable.dart';

/// Header data for C01. Each part is optional: a failed read hides that
/// part instead of breaking the page.
final class DiscoveryHome extends Equatable {
  const DiscoveryHome({
    this.displayName,
    this.availableDiamonds,
    this.onlineCount,
  });

  final String? displayName;
  final int? availableDiamonds;
  final int? onlineCount;

  @override
  List<Object?> get props => [displayName, availableDiamonds, onlineCount];
}
