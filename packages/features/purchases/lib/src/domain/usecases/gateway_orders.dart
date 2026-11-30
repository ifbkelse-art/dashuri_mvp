import 'package:dashuri_core/dashuri_core.dart';

import '../entities/checkout_outcome.dart';
import '../entities/gateway_order.dart';
import '../repositories/purchases_repository.dart';

typedef CreateOrderInput = ({
  String productId,
  IdempotencyKey key,
  String externalTransactionToken,
  String billingState,
});

/// POST /v1/purchases/orders for the user-choice alternative. Pass the SAME
/// key for every retry of one choice.
// Not final: application tests mock use cases.
class CreateGatewayOrder implements UseCase<GatewayOrder, CreateOrderInput> {
  const CreateGatewayOrder(this._repository);

  final PurchasesRepository _repository;

  @override
  Future<Result<GatewayOrder>> call(CreateOrderInput input) =>
      _repository.createOrder(
        input.productId,
        input.key,
        externalTransactionToken: input.externalTransactionToken,
        billingState: input.billingState,
      );
}

/// GET /v1/purchases/orders/{orderId}: the server's verdict (re-checked with
/// the provider while the order is open).
// Not final: application tests mock use cases.
class GetGatewayOrder implements UseCase<GatewayOrder, String> {
  const GetGatewayOrder(this._repository);

  final PurchasesRepository _repository;

  @override
  Future<Result<GatewayOrder>> call(String orderId) =>
      _repository.getOrder(orderId);
}

/// POST /v1/purchases/orders/{orderId}/verify with the checkout's success
/// values. The server verifies the signature and the capture; the app never
/// credits anything itself.
// Not final: application tests mock use cases.
class VerifyGatewayPayment
    implements
        UseCase<
          GatewayOrder,
          ({String orderId, CheckoutSucceeded outcome, IdempotencyKey key})
        > {
  const VerifyGatewayPayment(this._repository);

  final PurchasesRepository _repository;

  @override
  Future<Result<GatewayOrder>> call(
    ({String orderId, CheckoutSucceeded outcome, IdempotencyKey key}) input,
  ) => _repository.verifyPayment(input.orderId, input.outcome, input.key);
}

/// Opens the provider checkout and reports what it said.
// Not final: application tests mock use cases.
class OpenPaymentCheckout implements UseCase<CheckoutOutcome, GatewayOrder> {
  const OpenPaymentCheckout(this._repository);

  final PurchasesRepository _repository;

  @override
  Future<Result<CheckoutOutcome>> call(GatewayOrder order) async =>
      Success(await _repository.openCheckout(order));
}
