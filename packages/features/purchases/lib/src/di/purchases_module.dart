import 'package:dashuri_core/dashuri_core.dart';
import 'package:dashuri_network/dashuri_network.dart';
import 'package:get_it/get_it.dart';

import '../application/purchase_bloc.dart';
import '../application/purchase_history_cubit.dart';
import '../application/purchase_recovery.dart';
import '../data/datasources/demo_direct_razorpay_billing.dart';
import '../data/datasources/no_payment_checkout.dart';
import '../data/datasources/play_store_billing.dart';
import '../data/datasources/purchases_remote_data_source.dart';
import '../data/datasources/store_billing.dart';
import '../data/repositories/purchases_repository_impl.dart';
import '../domain/ports/payment_checkout.dart';
import '../domain/repositories/purchases_repository.dart';
import '../domain/usecases/gateway_orders.dart';
import '../domain/usecases/get_client_rails.dart';
import '../domain/usecases/load_diamond_packages.dart';
import '../domain/usecases/load_purchase_history.dart';
import '../domain/usecases/start_purchase.dart';
import '../domain/usecases/verify_purchase.dart';
import '../domain/usecases/watch_purchase_updates.dart';

/// Registers the purchases feature. Needs `ApiClient` and `SessionGateway`.
///
/// [userChoiceBilling] comes from AppConfig (`DASHURI_USER_CHOICE_BILLING`):
/// Google Play shows its user choice screen and Razorpay becomes the
/// alternative. Keep it OFF until Dashuri is enrolled in Google Play's user
/// choice billing program for India; Google Play Billing works either way.
///
/// [razorpayDirectDemo] is a DEVELOPMENT-ONLY demo (the caller passes it only
/// when `DASHURI_ENV=development`): Buy acts as if Razorpay was picked on
/// Google's choice screen. See [DemoDirectRazorpayBilling].
///
/// [directCheckout] lets the Buy page offer direct Razorpay (server channel
/// `web`) outside Google's choice screen. Development builds only: Google
/// Play's payments policy does not allow it in a Play-distributed app.
void registerPurchasesFeature(
  GetIt sl, {
  required bool userChoiceBilling,
  bool razorpayDirectDemo = false,
  bool directCheckout = false,
}) {
  if (razorpayDirectDemo) userChoiceBilling = true;
  sl
    ..registerLazySingleton<StoreBilling>(
      () => razorpayDirectDemo
          ? DemoDirectRazorpayBilling()
          : PlayStoreBilling(
              session: sl<SessionGateway>(),
              userChoiceBilling: userChoiceBilling,
            ),
    )
    ..registerLazySingleton<PaymentCheckout>(NoPaymentCheckout.new)
    ..registerLazySingleton<PurchasesRemoteDataSource>(
      () => PurchasesRemoteDataSource(sl<ApiClient>()),
    )
    ..registerLazySingleton<PurchasesRepository>(
      () => PurchasesRepositoryImpl(
        sl<PurchasesRemoteDataSource>(),
        sl<StoreBilling>(),
        sl<PaymentCheckout>(),
        userChoiceBilling: userChoiceBilling,
        razorpayDirectDemo: razorpayDirectDemo,
        directCheckout: directCheckout,
      ),
    )
    ..registerFactory<LoadDiamondPackages>(
      () => LoadDiamondPackages(sl<PurchasesRepository>()),
    )
    ..registerFactory<GetClientRails>(
      () => GetClientRails(sl<PurchasesRepository>()),
    )
    ..registerFactory<StartPurchase>(
      () => StartPurchase(sl<PurchasesRepository>()),
    )
    ..registerFactory<WatchPurchaseUpdates>(
      () => WatchPurchaseUpdates(sl<PurchasesRepository>()),
    )
    ..registerFactory<VerifyPurchase>(
      () => VerifyPurchase(sl<PurchasesRepository>()),
    )
    ..registerFactory<CreateGatewayOrder>(
      () => CreateGatewayOrder(sl<PurchasesRepository>()),
    )
    ..registerFactory<GetGatewayOrder>(
      () => GetGatewayOrder(sl<PurchasesRepository>()),
    )
    ..registerFactory<VerifyGatewayPayment>(
      () => VerifyGatewayPayment(sl<PurchasesRepository>()),
    )
    ..registerFactory<OpenPaymentCheckout>(
      () => OpenPaymentCheckout(sl<PurchasesRepository>()),
    )
    ..registerFactory<LoadPurchaseHistory>(
      () => LoadPurchaseHistory(sl<PurchasesRepository>()),
    )
    ..registerFactory<PurchaseHistoryCubit>(
      () => PurchaseHistoryCubit(sl<LoadPurchaseHistory>()),
    )
    ..registerLazySingleton<PurchaseRecovery>(
      () => PurchaseRecovery(sl<PurchasesRepository>()),
    )
    ..registerFactory<PurchaseBloc>(
      () => PurchaseBloc(
        sl<LoadDiamondPackages>(),
        sl<StartPurchase>(),
        sl<WatchPurchaseUpdates>(),
        sl<VerifyPurchase>(),
        clientRails: sl<GetClientRails>(),
        createOrder: sl<CreateGatewayOrder>(),
        getOrder: sl<GetGatewayOrder>(),
        verifyPayment: sl<VerifyGatewayPayment>(),
        openCheckout: sl<OpenPaymentCheckout>(),
      ),
    );
}
