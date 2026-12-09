import 'dart:async';

import 'package:bloc/bloc.dart';
import 'package:dashuri_core/dashuri_core.dart';
import 'package:equatable/equatable.dart';

import '../domain/entities/checkout_outcome.dart';
import '../domain/entities/diamond_package.dart';
import '../domain/entities/direct_checkout.dart';
import '../domain/entities/gateway_order.dart';
import '../domain/entities/payment_rail.dart';
import '../domain/entities/payment_result.dart';
import '../domain/entities/purchase_update.dart';
import '../domain/entities/purchase_verification.dart';
import '../domain/usecases/gateway_orders.dart';
import '../domain/usecases/get_client_rails.dart';
import '../domain/usecases/load_diamond_packages.dart';
import '../domain/usecases/start_purchase.dart';
import '../domain/usecases/verify_purchase.dart';
import '../domain/usecases/watch_purchase_updates.dart';

part 'purchase_event.dart';
part 'purchase_state.dart';

/// Polling plan for confirming an alternative-billing order with the server.
final class ConfirmSchedule {
  const ConfirmSchedule({
    this.delays = const [
      Duration(seconds: 2),
      Duration(seconds: 3),
      Duration(seconds: 5),
      Duration(seconds: 8),
      Duration(seconds: 10),
    ],
    this.budget = const Duration(seconds: 60),
  });

  /// Backoff between checks; the last value repeats.
  final List<Duration> delays;

  /// Stop polling (and show "pending") after about this long.
  final Duration budget;

  Duration delayFor(int attempt) =>
      delays[attempt < delays.length ? attempt : delays.length - 1];
}

typedef Sleep = Future<void> Function(Duration);

/// Buy-Diamonds flow, Approach B (Google Play Billing + Razorpay through
/// Google Play's user choice billing for India).
///
/// Pay always opens Google Play's purchase flow. With user choice billing
/// enabled, Google Play first shows ITS choice screen:
/// - Google Play chosen → Play sheet → Play update → server verification →
///   server result. One idempotency key per purchase token.
/// - Alternative chosen → Play hands over an external transaction token →
///   the user confirms their state (Google requires it for the report) →
///   the server creates the Razorpay order with the token → Razorpay checkout
///   → server verifies signature AND capture → server reports to Google.
///   The verdict always comes from the server.
// Not final: page tests mock the bloc.
class PurchaseBloc extends Bloc<PurchaseEvent, PurchaseState> {
  PurchaseBloc(
    this._load,
    this._start,
    this._watch,
    this._verify, {
    required GetClientRails clientRails,
    required CreateGatewayOrder createOrder,
    required GetGatewayOrder getOrder,
    required VerifyGatewayPayment verifyPayment,
    required OpenPaymentCheckout openCheckout,
    ConfirmSchedule schedule = const ConfirmSchedule(),
    Sleep? sleep,
  }) : _clientRails = clientRails,
       _createOrder = createOrder,
       _getOrder = getOrder,
       _verifyGateway = verifyPayment,
       _openCheckout = openCheckout,
       _schedule = schedule,
       _sleep = sleep ?? Future<void>.delayed,
       super(const PurchaseState()) {
    on<PurchasePackagesRequested>(_onPackagesRequested);
    on<PurchasePackageHighlighted>(
      (e, emit) => emit(state.copyWith(selectedProductId: e.productId)),
    );
    on<PurchasePackageSelected>(_onPackageSelected);
    on<PurchaseStoreUpdated>(_onStoreUpdated);
    on<PurchaseVerificationRetried>(_onVerificationRetried);
    on<PurchaseBillingStateSelected>(_onBillingStateSelected);
    on<PurchaseDirectSelected>(_onDirectSelected);
    on<PurchaseAlternativeAbandoned>(
      (e, emit) => emit(state.copyWith(status: PurchaseStatus.ready)),
    );
    _subscription = _watch(
      const NoInput(),
    ).listen((u) => add(PurchaseStoreUpdated(u)));
  }

  final LoadDiamondPackages _load;
  final StartPurchase _start;
  final WatchPurchaseUpdates _watch;
  final VerifyPurchase _verify;
  final GetClientRails _clientRails;
  final CreateGatewayOrder _createOrder;
  final GetGatewayOrder _getOrder;
  final VerifyGatewayPayment _verifyGateway;
  final OpenPaymentCheckout _openCheckout;
  final ConfirmSchedule _schedule;
  final Sleep _sleep;
  late final StreamSubscription<PurchaseUpdate> _subscription;

  final Map<String, IdempotencyKey> _keysByToken = {};
  PurchaseNeedsVerification? _lastPlayPurchase;

  Future<void> _onPackagesRequested(
    PurchasePackagesRequested e,
    Emitter<PurchaseState> emit,
  ) async {
    emit(state.copyWith(status: PurchaseStatus.loading));
    final (catalogue, client) = await (
      _load(const NoInput()),
      _clientRails(const NoInput()),
    ).wait;
    switch (catalogue) {
      case Err(:final failure):
        emit(state.copyWith(status: PurchaseStatus.failed, failure: failure));
      case Success(:final value):
        final clientRails = client.fold(
          onSuccess: (r) => r,
          onFailure: (_) => const <PaymentRail>{},
        );
        final preferred =
            e.productId ??
            state.selectedProductId ??
            _defaultSelection(value.packages);
        emit(
          state.copyWith(
            status: PurchaseStatus.ready,
            packages: value.packages,
            serverRails: value.rails,
            rails: value.rails.intersection(clientRails),
            currentBalance: value.currentBalance,
            selectedProductId: preferred,
            directBonusBps: value.directBonusBps,
            clearDirectBonus: value.directBonusBps == null,
          ),
        );
    }
  }

  static String? _defaultSelection(List<DiamondPackage> packages) {
    for (final p in packages) {
      if (p.badge != null) return p.productId;
    }
    return packages.isEmpty ? null : packages.first.productId;
  }

  Future<void> _onPackageSelected(
    PurchasePackageSelected e,
    Emitter<PurchaseState> emit,
  ) async {
    if (state.status != PurchaseStatus.initial &&
        !state.rails.contains(PaymentRail.googlePlay)) {
      emit(
        state.copyWith(
          status: PurchaseStatus.failed,
          failure: const PlatformFailure(code: 'billing_unavailable'),
        ),
      );
      return;
    }
    emit(
      state.copyWith(
        status: PurchaseStatus.inStore,
        selectedProductId: e.productId,
      ),
    );
    final result = await _start(e.productId);
    if (result case Err(:final failure)) {
      emit(state.copyWith(status: PurchaseStatus.failed, failure: failure));
    }
  }

  bool get _inAlternativeFlow => const {
    PurchaseStatus.choosingBillingState,
    PurchaseStatus.creatingOrder,
    PurchaseStatus.inCheckout,
    PurchaseStatus.confirming,
  }.contains(state.status);

  Future<void> _onStoreUpdated(
    PurchaseStoreUpdated e,
    Emitter<PurchaseState> emit,
  ) async {
    switch (e.update) {
      case final PurchaseAlternativeBillingChosen a:
        if (!state.rails.contains(PaymentRail.razorpay)) {
          // Defensive: only possible if Play shows a choice this build does
          // not support; Diamonds are never sold outside the program.
          emit(
            state.copyWith(
              status: PurchaseStatus.failed,
              failure: const PlatformFailure(code: 'alt_billing_unavailable'),
            ),
          );
          return;
        }
        emit(
          state.copyWith(
            status: PurchaseStatus.choosingBillingState,
            selectedProductId: a.productId,
            pendingAlternative: a,
          ),
        );
      case PurchasePending(:final productId):
        emit(
          state.copyWith(
            status: PurchaseStatus.pendingPayment,
            result: PaymentResult(
              rail: PaymentRail.googlePlay,
              outcome: PaymentOutcome.pending,
              orderId: '',
              productId: productId,
              diamonds: _diamondsOf(productId),
              amountPaise: _priceOf(productId),
            ),
          ),
        );
      case PurchaseCancelled():
        // Choosing the alternative ends Play's own flow; that is not a
        // cancellation of the alternative purchase.
        if (_inAlternativeFlow) return;
        emit(state.copyWith(status: PurchaseStatus.ready));
      case PurchaseStoreError(:final code):
        if (_inAlternativeFlow) return;
        emit(
          state.copyWith(
            status: PurchaseStatus.failed,
            failure: PlatformFailure(code: code),
          ),
        );
      case final PurchaseNeedsVerification p:
        _lastPlayPurchase = p;
        await _verifyPlay(p, emit);
    }
  }

  Future<void> _onVerificationRetried(
    PurchaseVerificationRetried e,
    Emitter<PurchaseState> emit,
  ) async {
    final p = _lastPlayPurchase;
    if (p != null) await _verifyPlay(p, emit);
  }

  Future<void> _verifyPlay(
    PurchaseNeedsVerification p,
    Emitter<PurchaseState> emit,
  ) async {
    emit(state.copyWith(status: PurchaseStatus.verifying));
    final key = _keysByToken.putIfAbsent(
      p.purchaseToken,
      IdempotencyKey.generate,
    );
    final result = await _verify((purchase: p, key: key));
    switch (result) {
      case Success(:final value):
        emit(
          state.copyWith(
            status: PurchaseStatus.completed,
            lastVerification: value,
            result: PaymentResult(
              rail: PaymentRail.googlePlay,
              outcome: switch (value.status) {
                'credited' => PaymentOutcome.success,
                'pending' => PaymentOutcome.pending,
                _ => PaymentOutcome.failed,
              },
              orderId: value.purchaseId,
              productId: p.productId,
              diamonds: _diamondsOf(p.productId),
              diamondsCredited: value.diamondsCredited,
              amountPaise: _priceOf(p.productId),
              failureCode: value.status == 'rejected'
                  ? 'purchase_rejected'
                  : null,
            ),
          ),
        );
      case Err(:final failure):
        emit(
          state.copyWith(
            status: PurchaseStatus.failed,
            failure: failure,
            canRetryVerification: true,
          ),
        );
    }
  }

  Future<void> _onBillingStateSelected(
    PurchaseBillingStateSelected e,
    Emitter<PurchaseState> emit,
  ) async {
    final alt = state.pendingAlternative;
    if (alt == null) return;
    // One key per Google token: a retried order request replays the same order.
    final key = _keysByToken.putIfAbsent(
      alt.externalTransactionToken,
      IdempotencyKey.generate,
    );
    emit(
      state.copyWith(
        status: PurchaseStatus.creatingOrder,
        billingState: e.billingState,
      ),
    );
    final created = await _createOrder((
      productId: alt.productId,
      key: key,
      externalTransactionToken: alt.externalTransactionToken,
      billingState: e.billingState,
    ));
    final GatewayOrder order;
    switch (created) {
      case Err(:final failure):
        emit(state.copyWith(status: PurchaseStatus.failed, failure: failure));
        return;
      case Success(:final value):
        order = value;
    }
    await _payOrder(order, emit);
  }

  Future<void> _onDirectSelected(
    PurchaseDirectSelected e,
    Emitter<PurchaseState> emit,
  ) async {
    if (state.directBonusBps == null) {
      emit(
        state.copyWith(
          status: PurchaseStatus.failed,
          failure: const PlatformFailure(code: 'rail_disabled'),
        ),
      );
      return;
    }
    emit(
      state.copyWith(
        status: PurchaseStatus.creatingOrder,
        selectedProductId: e.productId,
      ),
    );
    final created = await _createOrder((
      productId: e.productId,
      // A new key per tap: buying the same pack twice means two orders.
      key: IdempotencyKey.generate(),
      externalTransactionToken: directCheckoutToken,
      billingState: '',
    ));
    switch (created) {
      case Err(:final failure):
        emit(state.copyWith(status: PurchaseStatus.failed, failure: failure));
      case Success(:final value):
        await _payOrder(value, emit);
    }
  }

  /// Opens Razorpay for [order] and waits for the server's verdict.
  Future<void> _payOrder(
    GatewayOrder order,
    Emitter<PurchaseState> emit,
  ) async {
    emit(state.copyWith(status: PurchaseStatus.inCheckout, order: order));
    final opened = await _openCheckout(order);
    final outcome = opened.fold<CheckoutOutcome>(
      onSuccess: (o) => o,
      onFailure: (f) => CheckoutFailed(f.code),
    );
    if (isClosed) return;
    emit(state.copyWith(status: PurchaseStatus.confirming));
    final result = await _confirm(order, outcome);
    if (result == null) return; // bloc closed while polling
    emit(
      state.copyWith(
        status: PurchaseStatus.completed,
        result: result,
        clearPendingAlternative: true,
      ),
    );
  }

  /// Asks the server for the verdict: first with the checkout's success
  /// values (if any), then polling with backoff while the order is open.
  Future<PaymentResult?> _confirm(
    GatewayOrder order,
    CheckoutOutcome outcome,
  ) async {
    final checkoutCode = switch (outcome) {
      CheckoutSucceeded() => null,
      CheckoutDismissed() => 'payment_cancelled',
      CheckoutFailed(:final code) => code,
    };
    var latest = order;
    if (outcome is CheckoutSucceeded) {
      final key = IdempotencyKey.generate();
      for (var attempt = 0; attempt < 3; attempt++) {
        if (isClosed) return null;
        final r = await _verifyGateway((
          orderId: order.orderId,
          outcome: outcome,
          key: key,
        ));
        if (r case Success(:final value)) {
          latest = value;
          if (value.state.isFinal) {
            return PaymentResult.fromGatewayOrder(value);
          }
          break;
        }
        if (r case Err(:final failure)
            when failure.code == 'signature_invalid' ||
                failure.code == 'order_mismatch') {
          break;
        }
        await _sleep(_schedule.delayFor(attempt));
      }
    }
    var elapsed = Duration.zero;
    for (var attempt = 0; ; attempt++) {
      if (isClosed) return null;
      final r = await _getOrder(order.orderId);
      if (r case Success(:final value)) {
        latest = value;
        if (value.state.isFinal) {
          return PaymentResult.fromGatewayOrder(
            value,
            fallbackFailureCode: checkoutCode,
          );
        }
        if (checkoutCode != null && checkoutCode != 'external_wallet') {
          return PaymentResult.fromGatewayOrder(
            value,
          ).copyWith(outcome: PaymentOutcome.failed, failureCode: checkoutCode);
        }
      }
      if (elapsed >= _schedule.budget) break;
      final delay = _schedule.delayFor(attempt);
      await _sleep(delay);
      elapsed += delay;
    }
    return PaymentResult.fromGatewayOrder(
      latest,
    ).copyWith(outcome: PaymentOutcome.pending);
  }

  int? _diamondsOf(String productId) {
    for (final p in state.packages) {
      if (p.productId == productId) return p.diamonds;
    }
    return null;
  }

  int? _priceOf(String productId) {
    for (final p in state.packages) {
      if (p.productId == productId) return p.pricePaise;
    }
    return null;
  }

  @override
  Future<void> close() async {
    await _subscription.cancel();
    return super.close();
  }
}
