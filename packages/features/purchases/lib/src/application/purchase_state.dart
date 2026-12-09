part of 'purchase_bloc.dart';

enum PurchaseStatus {
  initial,
  loading,
  ready,

  /// The Play purchase flow (or Play's user choice screen) is open.
  inStore,

  /// Play reports the payment as pending (e.g. UPI awaiting approval).
  pendingPayment,

  /// The Play token is with the server.
  verifying,

  /// The user picked the alternative in Play's choice screen; Dashuri asks
  /// for the state Google requires in its report.
  choosingBillingState,

  /// Creating the Razorpay order on the server.
  creatingOrder,

  /// The Razorpay checkout UI is open.
  inCheckout,

  /// Asking the server for the Razorpay order's verdict (verify, polling).
  confirming,

  /// Flow finished; see [PurchaseState.result].
  completed,
  failed,
}

final class PurchaseState extends Equatable {
  const PurchaseState({
    this.status = PurchaseStatus.initial,
    this.packages = const [],
    this.rails = const {},
    this.serverRails = const {},
    this.currentBalance,
    this.selectedProductId,
    this.lastVerification,
    this.order,
    this.pendingAlternative,
    this.billingState,
    this.result,
    this.failure,
    this.canRetryVerification = false,
    this.directBonusBps,
  });

  final PurchaseStatus status;
  final List<DiamondPackage> packages;

  /// Rails usable now: enabled on the server AND supported by this device/build.
  final Set<PaymentRail> rails;

  /// Rails the server enabled (to explain why nothing is usable).
  final Set<PaymentRail> serverRails;
  final int? currentBalance;
  final String? selectedProductId;

  /// Server result for Play. Show the credited amount from here, never a client-side sum.
  final PurchaseVerification? lastVerification;

  /// The Razorpay order of the current alternative purchase.
  final GatewayOrder? order;

  /// Play's user choice selection awaiting the billing state.
  final PurchaseAlternativeBillingChosen? pendingAlternative;

  /// Last billing state the user confirmed (pre-selects the picker).
  final String? billingState;

  /// Server-confirmed outcome once the flow is finished.
  final PaymentResult? result;
  final Failure? failure;

  /// A Play token reached us but the server could not be asked; retrying
  /// re-sends it with the same idempotency key.
  final bool canRetryVerification;

  /// Server switch: non-null while paying with Razorpay in the app is on.
  final int? directBonusBps;

  /// Whether Google Play's choice screen may offer the alternative.
  bool get userChoiceAvailable => rails.contains(PaymentRail.razorpay);

  bool get isProcessing => const {
    PurchaseStatus.inStore,
    PurchaseStatus.verifying,
    PurchaseStatus.choosingBillingState,
    PurchaseStatus.creatingOrder,
    PurchaseStatus.inCheckout,
    PurchaseStatus.confirming,
  }.contains(status);

  DiamondPackage? get selectedPackage {
    for (final p in packages) {
      if (p.productId == selectedProductId) return p;
    }
    return null;
  }

  PurchaseState copyWith({
    PurchaseStatus? status,
    List<DiamondPackage>? packages,
    Set<PaymentRail>? rails,
    Set<PaymentRail>? serverRails,
    int? currentBalance,
    String? selectedProductId,
    PurchaseVerification? lastVerification,
    GatewayOrder? order,
    PurchaseAlternativeBillingChosen? pendingAlternative,
    bool clearPendingAlternative = false,
    String? billingState,
    PaymentResult? result,
    Failure? failure,
    bool canRetryVerification = false,
    int? directBonusBps,
    bool clearDirectBonus = false,
  }) => PurchaseState(
    status: status ?? this.status,
    packages: packages ?? this.packages,
    rails: rails ?? this.rails,
    serverRails: serverRails ?? this.serverRails,
    currentBalance: currentBalance ?? this.currentBalance,
    selectedProductId: selectedProductId ?? this.selectedProductId,
    lastVerification: lastVerification ?? this.lastVerification,
    order: order ?? this.order,
    pendingAlternative: clearPendingAlternative
        ? null
        : pendingAlternative ?? this.pendingAlternative,
    billingState: billingState ?? this.billingState,
    result: result ?? this.result,
    failure: failure,
    canRetryVerification: canRetryVerification,
    directBonusBps: clearDirectBonus
        ? null
        : directBonusBps ?? this.directBonusBps,
  );

  @override
  List<Object?> get props => [
    status,
    packages,
    rails,
    serverRails,
    currentBalance,
    selectedProductId,
    lastVerification,
    order,
    pendingAlternative,
    billingState,
    result,
    failure,
    canRetryVerification,
    directBonusBps,
  ];
}
