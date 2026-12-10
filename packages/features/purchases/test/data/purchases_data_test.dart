import 'dart:async';

import 'package:dashuri_core/dashuri_core.dart';
import 'package:feature_purchases/feature_purchases.dart' hide PurchaseStatus;
import 'package:feature_purchases/src/data/datasources/play_store_billing.dart';
import 'package:feature_purchases/src/data/datasources/purchases_remote_data_source.dart';
import 'package:feature_purchases/src/data/datasources/razorpay_checkout.dart';
import 'package:feature_purchases/src/data/datasources/sha256.dart';
import 'package:feature_purchases/src/data/models/purchases_json.dart';
import 'package:feature_purchases/src/data/repositories/purchases_repository_impl.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:in_app_purchase/in_app_purchase.dart';
import 'package:in_app_purchase_android/in_app_purchase_android.dart';
import 'package:mocktail/mocktail.dart';
import 'package:razorpay_flutter/razorpay_flutter.dart';

import '../helpers/fixtures.dart';

class _Remote extends Mock implements PurchasesRemoteDataSource {}

class _Store extends Mock implements StoreBilling {}

class _Checkout extends Mock implements PaymentCheckout {}

class _Iap extends Mock implements InAppPurchase {}

class _Session extends Mock implements SessionGateway {}

class _Details extends Mock implements PurchaseDetails {}

const purchase = PurchaseNeedsVerification(
  'dia_1199',
  purchaseToken: 'tok',
  orderId: null,
);

/// Stands in for the plugin: records options and lets the test fire events.
class _FakeRazorpay extends Mock implements Razorpay {
  final handlers = <String, Function>{};
  Map<String, dynamic>? opened;
  var cleared = false;

  @override
  void on(String event, Function handler, {bool rawMap = false}) =>
      handlers[event] = handler;

  @override
  void open(Map<String, dynamic> options) => opened = options;

  @override
  void clear() => cleared = true;
}

void main() {
  setUpAll(() {
    registerFallbackValue(purchase);
    registerFallbackValue(IdempotencyKey.generate());
    registerFallbackValue(
      PurchaseParam(
        productDetails: ProductDetails(
          id: 'x',
          title: '',
          description: '',
          price: '',
          rawPrice: 0,
          currencyCode: 'INR',
        ),
      ),
    );
    registerFallbackValue(_Details());
  });

  test('sha256Hex matches FIPS test vectors', () {
    expect(
      sha256Hex('abc'),
      'ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad',
    );
    expect(
      sha256Hex(''),
      'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855',
    );
    expect(
      sha256Hex('abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq'),
      '248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1',
    );
  });

  test('maps the catalogue with rails, prices and badges', () {
    final c = packageCatalogueFromJson({
      'items': [
        {
          'product_id': 'dia_1199',
          'diamonds': 54000,
          'price_paise': 119900,
          'label': 'Popular',
          'badge': 'Most popular',
          'provisional': true,
        },
      ],
      'rails': ['google_play', 'razorpay', 'cashfree', 'future_rail'],
      'approx_paise_per_diamond_milli': 2220,
    });
    expect(c.packages.single, popular);
    expect(c.rails, bothRails);
    expect(c.approxPaisePerDiamondMilli, 2220);
    final old = packageCatalogueFromJson({
      'items': [
        {'product_id': 'a', 'diamonds': 1},
      ],
    });
    expect(old.rails, {PaymentRail.googlePlay});
    expect(old.packages.single.pricePaise, isNull);
    expect(old.directBonusBps, isNull);
    final direct = packageCatalogueFromJson({
      'items': [
        {'product_id': 'a', 'diamonds': 1},
      ],
      'direct_checkout': {'bonus_bps': 1000},
    });
    expect(direct.directBonusBps, 1000);
    expect(direct.packages.single.directDiamonds, isNull);
    expect(direct.packages.single.directAmount(1000), 1);
    // Economy V2: each pack carries what paying Razorpay directly credits.
    final v2 = packageCatalogueFromJson({
      'items': [
        {
          'product_id': 'diamonds_1020',
          'diamonds': 1020,
          'direct_diamonds': 1200,
          'price_paise': 1900,
        },
      ],
      'direct_checkout': {'bonus_bps': 0},
    });
    expect(v2.packages.single.directDiamonds, 1200);
    expect(v2.packages.single.directAmount(0), 1200);
    expect(v2.packages.single.diamonds, 1020);
  });

  test('gateway order carries the buyer phone for the Razorpay prefill', () {
    final o = gatewayOrderFromJson({
      'order_id': 'dsh_1',
      'product_id': 'dia_1199',
      'amount_paise': 119900,
      'currency': 'INR',
      'diamonds': 59400,
      'environment': 'test',
      'state': 'created',
      'contact': '+919999999999',
    });
    expect(o.contact, '+919999999999');
  });

  test('gateway order', () {
    final o = gatewayOrderFromJson({
      'order_id': 'dsh_1',
      'provider': 'razorpay',
      'provider_order_id': 'order_1',
      'key_id': 'rzp_test_k',
      'product_id': 'dia_1199',
      'amount_paise': 119900,
      'currency': 'INR',
      'diamonds': 54000,
      'environment': 'test',
      'state': 'credited',
      'refund_state': 'none',
      'diamonds_credited': 54000,
      'checkout_name': 'Dashuri',
      'description': '54000 Diamonds',
    });
    expect(o.state, GatewayOrderState.credited);
    expect(o.keyId, 'rzp_test_k');
    expect(o.providerOrderId, 'order_1');
    expect(
      GatewayOrderState.fromWire('something_new'),
      GatewayOrderState.created,
    );
  });

  test('purchase history item', () {
    final h = purchaseHistoryItemFromJson({
      'purchase_id': 'p1',
      'product_id': 'dia_99',
      'diamonds': 4000,
      'price_paise': 9900,
      'rail': 'razorpay',
      'state': 'reversed',
      'order_id': 'dsh_1',
      'created_at': '2026-11-30T10:00:00Z',
      'refund_state': 'full',
    });
    expect(h.state, 'reversed');
    expect(h.createdAt.isUtc, isTrue);
  });

  group('PurchasesRepositoryImpl', () {
    late _Remote remote;
    late _Store store;
    late PurchasesRepositoryImpl repo;

    setUp(() {
      remote = _Remote();
      store = _Store();
      repo = PurchasesRepositoryImpl(
        remote,
        store,
        _Checkout(),
        userChoiceBilling: true,
      );
      when(
        () => store.complete(any()),
      ).thenAnswer((_) async => const Success(null));
    });

    for (final (status, completes) in [
      ('credited', true),
      ('rejected', true),
      ('pending', false),
    ]) {
      test(
        'verify $status ${completes ? 'completes' : 'does not complete'} with Play',
        () async {
          when(() => remote.verifyGooglePlay(any(), any())).thenAnswer(
            (_) async => Success(
              PurchaseVerification(
                purchaseId: 'p',
                status: status,
                diamondsCredited: 0,
              ),
            ),
          );
          await repo.verify(purchase, IdempotencyKey.generate());
          if (completes) {
            verify(() => store.complete('tok')).called(1);
          } else {
            verifyNever(() => store.complete(any()));
          }
        },
      );
    }

    test('verify failure never completes', () async {
      when(
        () => remote.verifyGooglePlay(any(), any()),
      ).thenAnswer((_) async => const Err(NetworkFailure()));
      await repo.verify(purchase, IdempotencyKey.generate());
      verifyNever(() => store.complete(any()));
    });

    test('two verifies of the same token at once make one request', () async {
      final gate = Completer<Result<PurchaseVerification>>();
      when(
        () => remote.verifyGooglePlay(any(), any()),
      ).thenAnswer((_) => gate.future);
      final a = repo.verify(purchase, IdempotencyKey.generate());
      final b = repo.verify(purchase, IdempotencyKey.generate());
      gate.complete(
        const Success(
          PurchaseVerification(
            purchaseId: 'p',
            status: 'credited',
            diamondsCredited: 4000,
          ),
        ),
      );
      final results = await Future.wait([a, b]);
      verify(() => remote.verifyGooglePlay(any(), any())).called(1);
      verify(() => store.complete('tok')).called(1);
      expect(results[0], isA<Success<PurchaseVerification>>());
      expect(results[1], isA<Success<PurchaseVerification>>());
    });

    test('a later verify of the same token is sent again', () async {
      when(
        () => remote.verifyGooglePlay(any(), any()),
      ).thenAnswer((_) async => const Err(NetworkFailure()));
      await repo.verify(purchase, IdempotencyKey.generate());
      await repo.verify(purchase, IdempotencyKey.generate());
      verify(() => remote.verifyGooglePlay(any(), any())).called(2);
    });

    test('loadPackages merges Play prices and the balance', () async {
      when(() => remote.catalogue()).thenAnswer(
        (_) async => const Success(
          PackageCatalogue(packages: [popular], rails: bothRails),
        ),
      );
      when(
        () => remote.availableDiamonds(),
      ).thenAnswer((_) async => const Success(12480));
      when(() => store.isAvailable()).thenAnswer((_) async => true);
      when(
        () => store.queryPrices(any()),
      ).thenAnswer((_) async => const Success({'dia_1199': '₹1,199.00'}));
      final c = (await repo.loadPackages() as Success<PackageCatalogue>).value;
      expect(c.packages.single.storePrice, '₹1,199.00');
      expect(c.currentBalance, 12480);
    });

    test('loadPackages keeps the direct Razorpay switch only when the build '
        'allows direct checkout (development)', () async {
      when(() => remote.catalogue()).thenAnswer(
        (_) async => const Success(
          PackageCatalogue(packages: [popular], directBonusBps: 1000),
        ),
      );
      when(
        () => remote.availableDiamonds(),
      ).thenAnswer((_) async => const Success(1));
      when(() => store.isAvailable()).thenAnswer((_) async => false);
      final dev = PurchasesRepositoryImpl(
        remote,
        store,
        _Checkout(),
        userChoiceBilling: false,
        directCheckout: true,
      );
      final c = (await dev.loadPackages() as Success<PackageCatalogue>).value;
      expect(c.directBonusBps, 1000);
    });

    test('loadPackages hides direct Razorpay in store builds, even when the '
        'server offers it (Play payments policy)', () async {
      when(() => remote.catalogue()).thenAnswer(
        (_) async => const Success(
          PackageCatalogue(packages: [popular], directBonusBps: 1000),
        ),
      );
      when(
        () => remote.availableDiamonds(),
      ).thenAnswer((_) async => const Success(1));
      when(() => store.isAvailable()).thenAnswer((_) async => false);
      final c = (await repo.loadPackages() as Success<PackageCatalogue>).value;
      expect(c.directBonusBps, isNull);
    });

    test(
      'clientRails: Play when available; Razorpay only with user choice',
      () async {
        when(() => store.isAvailable()).thenAnswer((_) async => false);
        // The alternative is only reachable through Play's choice screen.
        expect(await repo.clientRails(), isEmpty);
        when(() => store.isAvailable()).thenAnswer((_) async => true);
        expect(await repo.clientRails(), bothRails);
        final off = PurchasesRepositoryImpl(
          remote,
          store,
          _Checkout(),
          userChoiceBilling: false,
        );
        expect(await off.clientRails(), {PaymentRail.googlePlay});
      },
    );

    test('alternative order carries the Play token and state', () async {
      when(
        () => remote.createOrder(
          any(),
          any(),
          externalTransactionToken: any(named: 'externalTransactionToken'),
          billingState: any(named: 'billingState'),
        ),
      ).thenAnswer((_) async => Success(order()));
      await repo.createOrder(
        'dia_1199',
        IdempotencyKey.generate(),
        externalTransactionToken: 'tok',
        billingState: 'KERALA',
      );
      verify(
        () => remote.createOrder(
          'dia_1199',
          any(),
          externalTransactionToken: 'tok',
          billingState: 'KERALA',
        ),
      ).called(1);
    });
  });

  group('PlayStoreBilling', () {
    late _Iap iap;
    late _Session session;
    late PlayStoreBilling billing;
    late StreamController<List<PurchaseDetails>> stream;
    final product = ProductDetails(
      id: 'dia_1199',
      title: 'Popular',
      description: '',
      price: '₹1,199.00',
      rawPrice: 1199,
      currencyCode: 'INR',
    );

    setUp(() {
      iap = _Iap();
      session = _Session();
      stream = StreamController<List<PurchaseDetails>>.broadcast();
      billing = PlayStoreBilling(
        session: session,
        iap: iap,
        isAndroid: () => true,
      );
      when(() => iap.isAvailable()).thenAnswer((_) async => true);
      when(() => iap.purchaseStream).thenAnswer((_) => stream.stream);
      when(
        () => iap.restorePurchases(
          applicationUserName: any(named: 'applicationUserName'),
        ),
      ).thenAnswer((_) async {});
      when(() => iap.queryProductDetails(any())).thenAnswer(
        (_) async => ProductDetailsResponse(
          productDetails: [product],
          notFoundIDs: const [],
        ),
      );
      when(() => session.currentSession).thenReturn(
        AuthSession(userId: 'user-1', expiresAt: DateTime.utc(2030)),
      );
    });
    tearDown(() => stream.close());

    test('not on Android → unavailable, no plugin calls', () async {
      final b = PlayStoreBilling(
        session: session,
        iap: iap,
        isAndroid: () => false,
      );
      expect(await b.isAvailable(), isFalse);
      expect(await b.queryPrices({'a'}), isA<Err<Map<String, String>>>());
      verifyNever(() => iap.isAvailable());
    });

    test('buyConsumable with hashed user id and autoConsume off', () async {
      when(
        () => iap.buyConsumable(
          purchaseParam: any(named: 'purchaseParam'),
          autoConsume: any(named: 'autoConsume'),
        ),
      ).thenAnswer((_) async => true);
      final r = await billing.launchPurchase('dia_1199');
      expect(r, isA<Success<void>>());
      final captured = verify(
        () => iap.buyConsumable(
          purchaseParam: captureAny(named: 'purchaseParam'),
          autoConsume: false,
        ),
      ).captured;
      final param = captured.single as PurchaseParam;
      expect(param.productDetails.id, 'dia_1199');
      expect(param.applicationUserName, sha256Hex('user-1'));
    });

    test('unknown product fails without opening Play', () async {
      when(() => iap.queryProductDetails(any())).thenAnswer(
        (_) async => ProductDetailsResponse(
          productDetails: const [],
          notFoundIDs: const ['nope'],
        ),
      );
      final r = await billing.launchPurchase('nope');
      expect((r as Err<void>).failure.code, 'product_not_found');
    });

    // Regression (2026-11-27): a purchase paid in Play but never verified
    // (app killed in between) was never reported again, so the customer
    // paid without getting Diamonds and the pack stayed "owned".
    test('recoverUnfinished asks Play to re-deliver owned purchases', () async {
      final d = _Details();
      when(() => d.status).thenReturn(PurchaseStatus.restored);
      when(() => d.productID).thenReturn('dia_1199');
      when(() => d.purchaseID).thenReturn('GPA.7');
      when(() => d.verificationData).thenReturn(
        PurchaseVerificationData(
          localVerificationData: '',
          serverVerificationData: 'tok-stuck',
          source: 'google_play',
        ),
      );
      final got = <PurchaseUpdate>[];
      final sub = billing.updates().listen(got.add);
      await Future<void>.delayed(Duration.zero);
      // Listening alone does not hit Play.
      verifyNever(
        () => iap.restorePurchases(
          applicationUserName: any(named: 'applicationUserName'),
        ),
      );
      await billing.recoverUnfinished();
      verify(
        () => iap.restorePurchases(applicationUserName: sha256Hex('user-1')),
      ).called(1);
      stream.add([d]);
      await Future<void>.delayed(Duration.zero);
      expect(
        got.single,
        const PurchaseNeedsVerification(
          'dia_1199',
          purchaseToken: 'tok-stuck',
          orderId: 'GPA.7',
        ),
      );
      await sub.cancel();
    });

    test(
      'recoverUnfinished is a no-op when signed out or off Android',
      () async {
        when(() => session.currentSession).thenReturn(null);
        await billing.recoverUnfinished();
        await PlayStoreBilling(
          session: session,
          iap: iap,
          isAndroid: () => false,
        ).recoverUnfinished();
        verifyNever(
          () => iap.restorePurchases(
            applicationUserName: any(named: 'applicationUserName'),
          ),
        );
      },
    );

    test('recoverUnfinished swallows store errors', () async {
      when(
        () => iap.restorePurchases(
          applicationUserName: any(named: 'applicationUserName'),
        ),
      ).thenThrow(Exception('billing disconnected'));
      await billing.recoverUnfinished();
    });

    test('maps purchase updates and completes only on request', () async {
      final d = _Details();
      when(() => d.status).thenReturn(PurchaseStatus.purchased);
      when(() => d.productID).thenReturn('dia_1199');
      when(() => d.purchaseID).thenReturn('GPA.1');
      when(() => d.pendingCompletePurchase).thenReturn(true);
      when(() => d.verificationData).thenReturn(
        PurchaseVerificationData(
          localVerificationData: '',
          serverVerificationData: 'tok-9',
          source: 'google_play',
        ),
      );
      when(() => iap.completePurchase(any())).thenAnswer((_) async {});
      final updates = <PurchaseUpdate>[];
      final sub = billing.updates().listen(updates.add);
      stream.add([d]);
      await Future<void>.delayed(Duration.zero);
      expect(
        updates.single,
        const PurchaseNeedsVerification(
          'dia_1199',
          purchaseToken: 'tok-9',
          orderId: 'GPA.1',
        ),
      );
      verifyNever(() => iap.completePurchase(any()));
      await billing.complete('tok-9');
      verify(() => iap.completePurchase(d)).called(1);
      await sub.cancel();
    });

    test(
      'user choice: billing choice mode set once before Play opens',
      () async {
        var enabled = 0;
        final choices =
            StreamController<GooglePlayUserChoiceDetails>.broadcast();
        addTearDown(choices.close);
        final ucb = PlayStoreBilling(
          session: session,
          iap: iap,
          isAndroid: () => true,
          userChoiceBilling: true,
          enableUserChoice: () async => enabled++,
          userChoiceDetails: () => choices.stream,
        );
        when(
          () => iap.buyConsumable(
            purchaseParam: any(named: 'purchaseParam'),
            autoConsume: any(named: 'autoConsume'),
          ),
        ).thenAnswer((_) async => true);
        await ucb.launchPurchase('dia_1199');
        await ucb.launchPurchase('dia_1199');
        expect(enabled, 1);

        final updates = <PurchaseUpdate>[];
        final sub = ucb.updates().listen(updates.add);
        choices.add(
          const GooglePlayUserChoiceDetails(
            originalExternalTransactionId: '',
            externalTransactionToken: 'ext-tok',
            products: [
              GooglePlayUserChoiceDetailsProduct(
                id: 'dia_1199',
                offerToken: '',
                productType: GooglePlayProductType.inapp,
              ),
            ],
          ),
        );
        await Future<void>.delayed(Duration.zero);
        expect(updates, [
          const PurchaseAlternativeBillingChosen(
            'dia_1199',
            externalTransactionToken: 'ext-tok',
          ),
        ]);
        await sub.cancel();
      },
    );

    test('without user choice no choice mode is set', () async {
      var enabled = 0;
      final plain = PlayStoreBilling(
        session: session,
        iap: iap,
        isAndroid: () => true,
        enableUserChoice: () async => enabled++,
      );
      when(
        () => iap.buyConsumable(
          purchaseParam: any(named: 'purchaseParam'),
          autoConsume: any(named: 'autoConsume'),
        ),
      ).thenAnswer((_) async => true);
      await plain.launchPurchase('dia_1199');
      expect(enabled, 0);
    });
  });
  group('razorpay checkout', () {
    test(
      'opens with the public key, provider order and server amount',
      () async {
        final fake = _FakeRazorpay();
        final checkout = RazorpayCheckout(factory: () => fake);
        final future = checkout.open(order());
        await Future<void>.delayed(Duration.zero);
        expect(fake.opened?['key'], 'rzp_test_k');
        expect(fake.opened?['order_id'], 'order_1');
        expect(fake.opened?['amount'], 119900);
        expect(fake.opened?['currency'], 'INR');
        expect(fake.opened!.keys, isNot(contains('secret')));
        (fake.handlers[Razorpay.EVENT_PAYMENT_SUCCESS]!
            as void Function(PaymentSuccessResponse))(
          PaymentSuccessResponse('pay_1', 'order_1', 'sig', null),
        );
        expect(await future, success);
        expect(fake.cleared, isTrue);
      },
    );

    test('cancel maps to dismissed; errors map to codes', () async {
      for (final (code, want) in [
        (Razorpay.PAYMENT_CANCELLED, const CheckoutDismissed()),
        (
          Razorpay.NETWORK_ERROR,
          const CheckoutFailed('network_unavailable', message: 'm'),
        ),
        (
          Razorpay.UNKNOWN_ERROR,
          const CheckoutFailed('payment_failed', message: 'm'),
        ),
      ]) {
        final fake = _FakeRazorpay();
        final future = RazorpayCheckout(factory: () => fake).open(order());
        await Future<void>.delayed(Duration.zero);
        (fake.handlers[Razorpay.EVENT_PAYMENT_ERROR]!
            as void Function(PaymentFailureResponse))(
          PaymentFailureResponse(code, 'm', null),
        );
        expect(await future, want);
      }
    });

    test('an order without a key never opens the checkout', () async {
      final fake = _FakeRazorpay();
      const o = GatewayOrder(
        orderId: 'dsh_1',
        provider: 'razorpay',
        providerOrderId: '',
        keyId: '',
        productId: 'dia_1199',
        amountPaise: 119900,
        currency: 'INR',
        diamonds: 54000,
        environment: 'test',
        state: GatewayOrderState.created,
        diamondsCredited: 0,
      );
      expect(
        await RazorpayCheckout(factory: () => fake).open(o),
        const CheckoutFailed('checkout_unavailable'),
      );
      expect(fake.opened, isNull);
    });
  });
}
