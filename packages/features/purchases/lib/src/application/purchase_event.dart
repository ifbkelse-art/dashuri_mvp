part of 'purchase_bloc.dart';

sealed class PurchaseEvent extends Equatable {
  const PurchaseEvent();

  @override
  List<Object?> get props => [];
}

/// Loads the catalogue and the rails usable on this device. [productId]
/// preselects a package (checkout W03).
final class PurchasePackagesRequested extends PurchaseEvent {
  const PurchasePackagesRequested({this.productId});

  final String? productId;

  @override
  List<Object?> get props => [productId];
}

/// The user highlighted a package in the W02 grid (no payment yet).
final class PurchasePackageHighlighted extends PurchaseEvent {
  const PurchasePackageHighlighted(this.productId);

  final String productId;

  @override
  List<Object?> get props => [productId];
}

/// Pay: opens Google Play's purchase flow (with user choice billing on,
/// Google Play's choice screen comes first).
final class PurchasePackageSelected extends PurchaseEvent {
  const PurchasePackageSelected(this.productId);

  final String productId;

  @override
  List<Object?> get props => [productId];
}

final class PurchaseStoreUpdated extends PurchaseEvent {
  const PurchaseStoreUpdated(this.update);

  final PurchaseUpdate update;

  @override
  List<Object?> get props => [update];
}

/// Retry sending the last Play purchase token (same idempotency key).
final class PurchaseVerificationRetried extends PurchaseEvent {
  const PurchaseVerificationRetried();
}

/// The user confirmed their state after choosing the alternative billing
/// system; continue with Razorpay.
final class PurchaseBillingStateSelected extends PurchaseEvent {
  const PurchaseBillingStateSelected(this.billingState);

  /// One of IndianBillingStates.values.
  final String billingState;

  @override
  List<Object?> get props => [billingState];
}

/// The user closed the state step without paying.
final class PurchaseAlternativeAbandoned extends PurchaseEvent {
  const PurchaseAlternativeAbandoned();
}

/// Pay with Razorpay inside the app (the Razorpay tab): no Google Play step.
final class PurchaseDirectSelected extends PurchaseEvent {
  const PurchaseDirectSelected(this.productId);

  final String productId;

  @override
  List<Object?> get props => [productId];
}
