/// Diamond purchases, Approach B: Google Play Billing, plus Razorpay as the
/// alternative under Google Play's user choice billing (India). Server
/// verification only; the app never credits Diamonds.
library;

export 'src/application/payment_result_cubit.dart';
export 'src/application/purchase_bloc.dart';
export 'src/application/purchase_history_cubit.dart';
export 'src/application/purchase_recovery.dart';
export 'src/data/datasources/store_billing.dart';
export 'src/di/purchases_module.dart';
export 'src/domain/entities/billing_state.dart';
export 'src/domain/entities/checkout_outcome.dart';
export 'src/domain/entities/diamond_package.dart';
export 'src/domain/entities/direct_checkout.dart';
export 'src/domain/entities/gateway_order.dart';
export 'src/domain/entities/package_catalogue.dart';
export 'src/domain/entities/payment_rail.dart';
export 'src/domain/entities/payment_result.dart';
export 'src/domain/entities/purchase_history_item.dart';
export 'src/domain/entities/purchase_update.dart';
export 'src/domain/entities/purchase_verification.dart';
export 'src/domain/ports/payment_checkout.dart';
export 'src/domain/repositories/purchases_repository.dart';
export 'src/domain/usecases/gateway_orders.dart';
export 'src/domain/usecases/get_client_rails.dart';
export 'src/domain/usecases/load_diamond_packages.dart';
export 'src/domain/usecases/load_purchase_history.dart';
export 'src/domain/usecases/start_purchase.dart';
export 'src/domain/usecases/verify_purchase.dart';
export 'src/domain/usecases/watch_purchase_updates.dart';
export 'src/presentation/pages/buy_diamonds_page.dart';
export 'src/presentation/pages/checkout_page.dart';
export 'src/presentation/pages/payment_result_page.dart';
export 'src/presentation/pages/purchase_history_page.dart';
export 'src/routes/purchases_routes.dart';
