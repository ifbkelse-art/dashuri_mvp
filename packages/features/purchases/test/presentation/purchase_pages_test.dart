import 'package:bloc_test/bloc_test.dart';
import 'package:dashuri_core/dashuri_core.dart';
import 'package:dashuri_navigation/dashuri_navigation.dart';
import 'package:feature_purchases/feature_purchases.dart';
import 'package:flutter/material.dart';
import 'package:flutter_bloc/flutter_bloc.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mocktail/mocktail.dart';

import '../helpers/fixtures.dart';
import '../helpers/pump.dart';

class _Bloc extends MockBloc<PurchaseEvent, PurchaseState>
    implements PurchaseBloc {}

class _ResultCubit extends MockCubit<PaymentResultState>
    implements PaymentResultCubit {}

class _HistoryCubit extends MockCubit<PurchaseHistoryState>
    implements PurchaseHistoryCubit {}

const ready = PurchaseState(
  status: PurchaseStatus.ready,
  packages: [starter, popular],
  rails: bothRails,
  serverRails: bothRails,
  currentBalance: 12480,
  selectedProductId: 'dia_1199',
);

const readyDirect = PurchaseState(
  status: PurchaseStatus.ready,
  packages: [starter, popular],
  rails: bothRails,
  serverRails: bothRails,
  currentBalance: 12480,
  selectedProductId: 'dia_1199',
  directBonusBps: 1000,
);

Widget withBloc(PurchaseBloc b, Widget child) =>
    BlocProvider<PurchaseBloc>.value(value: b, child: child);

void main() {
  setUpAll(() => registerFallbackValue(const PurchasePackagesRequested()));

  test('state labels read naturally', () {
    expect(IndianBillingStates.label('TAMIL NADU'), 'Tamil Nadu');
    expect(
      IndianBillingStates.label('DADRA AND NAGAR HAVELI AND DAMAN AND DIU'),
      'Dadra and Nagar Haveli and Daman and Diu',
    );
    expect(IndianBillingStates.values, hasLength(38));
  });

  test('W02 grid columns: 2 on phones, 3–4 on tablets', () {
    expect(BuyDiamondsPage.columnsFor(360), 2);
    expect(BuyDiamondsPage.columnsFor(700), 3);
    expect(BuyDiamondsPage.columnsFor(1024), 4);
  });

  for (final size in [phone, tablet]) {
    group('at ${size.width.toInt()}x${size.height.toInt()}', () {
      // Phase 9 accessibility.
      testWidgets('W02 meets tap-target and label guidelines', (tester) async {
        final handle = tester.ensureSemantics();
        final b = _Bloc();
        when(() => b.state).thenReturn(ready);
        await pumpPage(
          tester,
          withBloc(
            b,
            const BuyDiamondsPage(ratePerMinute: 2400, hostName: 'Ananya'),
          ),
          size: size,
        );
        await expectLater(tester, meetsGuideline(androidTapTargetGuideline));
        await expectLater(tester, meetsGuideline(labeledTapTargetGuideline));
        handle.dispose();
      });

      testWidgets('W02 packages, hint, provisional note and Continue', (
        tester,
      ) async {
        final b = _Bloc();
        when(() => b.state).thenReturn(ready);
        await pumpPage(
          tester,
          withBloc(
            b,
            const BuyDiamondsPage(ratePerMinute: 2400, hostName: 'Ananya'),
          ),
          size: size,
          textScale: 1.3,
        );
        expect(find.textContaining(amount('54,000')), findsOneWidget);
        expect(find.text('MOST POPULAR'), findsOneWidget);
        expect(find.text('≈ 22 min with Ananya'), findsOneWidget);
        expect(find.textContaining('provisional'), findsOneWidget);
        expect(find.textContaining(amount('12,480')), findsOneWidget);
        expect(tester.takeException(), isNull);
        await tester.tap(find.text('STARTER'));
        verify(
          () => b.add(const PurchasePackageHighlighted('dia_99')),
        ).called(1);
        await tester.tap(find.text('Continue · ₹1,199'));
        await tester.pumpAndSettle();
        expect(find.text('route:/wallet/checkout/dia_1199'), findsOneWidget);
      });

      testWidgets('W02 error with retry', (tester) async {
        final b = _Bloc();
        when(() => b.state).thenReturn(
          const PurchaseState(
            status: PurchaseStatus.failed,
            failure: NetworkFailure(),
          ),
        );
        await pumpPage(
          tester,
          withBloc(b, const BuyDiamondsPage()),
          size: size,
        );
        await tester.tap(find.text('Try again'));
        verify(() => b.add(const PurchasePackagesRequested())).called(1);
      });

      testWidgets(
        'W02 purchases switched off: balance only, no prices or buy',
        (tester) async {
          final b = _Bloc();
          when(() => b.state).thenReturn(ready);
          await pumpPage(
            tester,
            AppCapabilities(
              inAppPurchases: false,
              child: withBloc(b, const BuyDiamondsPage()),
            ),
            size: size,
          );
          expect(
            find.text("Buying Diamonds isn't available in this app"),
            findsOneWidget,
          );
          expect(find.textContaining('₹'), findsNothing);
          expect(find.textContaining('Continue'), findsNothing);
          expect(find.textContaining('http'), findsNothing);
          expect(find.textContaining(amount('12,480')), findsOneWidget);
          expect(find.text('Purchase history'), findsOneWidget);
        },
      );

      testWidgets('W03 Pay opens Google Play (which shows its choice screen)', (
        tester,
      ) async {
        final b = _Bloc();
        when(() => b.state).thenReturn(ready);
        await pumpPage(
          tester,
          withBloc(b, const CheckoutPage(productId: 'dia_1199')),
          size: size,
        );
        expect(find.text('Includes GST'), findsOneWidget);
        expect(
          find.textContaining('Google Play will ask how you want to pay'),
          findsOneWidget,
        );
        await tester.tap(find.text('Pay ₹1,199'));
        await tester.pump();
        verify(
          () => b.add(const PurchasePackageSelected('dia_1199')),
        ).called(1);
      });

      testWidgets(
        'Razorpay tab: bonus shown, switch hides it, Continue → rail',
        (tester) async {
          final b = _Bloc();
          when(() => b.state).thenReturn(readyDirect);
          await pumpPage(
            tester,
            withBloc(b, const BuyDiamondsPage()),
            size: size,
          );
          expect(find.text('Google Play'), findsOneWidget);
          expect(find.textContaining('+5,400 extra'), findsNothing);
          await tester.tap(find.text('Razorpay'));
          await tester.pumpAndSettle();
          expect(find.textContaining('59,400'), findsOneWidget);
          expect(find.textContaining('+5,400 extra'), findsOneWidget);
          await tester.tap(find.text('Continue · ₹1,199'));
          await tester.pumpAndSettle();
          expect(
            find.text('route:/wallet/checkout/dia_1199?rail=razorpay'),
            findsOneWidget,
          );
        },
      );

      testWidgets('Economy V2 server: each pack carries its Razorpay amount', (
        tester,
      ) async {
        const v2Popular = DiamondPackage(
          productId: 'dia_1199',
          diamonds: 54000,
          directDiamonds: 63530,
          pricePaise: 119900,
          label: 'Popular',
        );
        final b = _Bloc();
        when(() => b.state).thenReturn(
          const PurchaseState(
            status: PurchaseStatus.ready,
            packages: [starter, v2Popular],
            rails: bothRails,
            serverRails: bothRails,
            currentBalance: 12480,
            selectedProductId: 'dia_1199',
            directBonusBps: 0,
          ),
        );
        await pumpPage(
          tester,
          withBloc(b, const BuyDiamondsPage()),
          size: size,
        );
        expect(find.textContaining('63,530'), findsNothing);
        await tester.tap(find.text('Razorpay'));
        await tester.pumpAndSettle();
        expect(find.textContaining('63,530'), findsOneWidget);
        expect(find.textContaining('+9,530 extra'), findsOneWidget);
        expect(
          find.textContaining('more Diamonds than with Google Play'),
          findsOneWidget,
        );
      });

      testWidgets('no Razorpay tab while the server switch is off', (
        tester,
      ) async {
        final b = _Bloc();
        when(() => b.state).thenReturn(ready);
        await pumpPage(
          tester,
          withBloc(b, const BuyDiamondsPage()),
          size: size,
        );
        expect(find.byType(SegmentedButton<bool>), findsNothing);
      });

      testWidgets('direct checkout Pay sends the direct event', (tester) async {
        final b = _Bloc();
        when(() => b.state).thenReturn(readyDirect);
        await pumpPage(
          tester,
          withBloc(b, const CheckoutPage(productId: 'dia_1199', direct: true)),
          size: size,
        );
        expect(find.textContaining('incl. 5,400 extra'), findsOneWidget);
        await tester.tap(find.text('Pay ₹1,199'));
        await tester.pump();
        verify(() => b.add(const PurchaseDirectSelected('dia_1199'))).called(1);
      });

      testWidgets('W03 Pay is disabled without a usable rail', (tester) async {
        final b = _Bloc();
        when(() => b.state).thenReturn(
          const PurchaseState(
            status: PurchaseStatus.ready,
            packages: [popular],
            serverRails: bothRails,
          ),
        );
        await pumpPage(
          tester,
          withBloc(b, const CheckoutPage(productId: 'dia_1199')),
          size: size,
        );
        expect(find.textContaining('needs Google Play'), findsOneWidget);
        await tester.tap(find.text('Pay ₹1,199'));
        await tester.pump();
        verifyNever(() => b.add(any()));
      });

      testWidgets('W03 without user choice: Google Play only', (tester) async {
        final b = _Bloc();
        when(
          () => b.state,
        ).thenReturn(ready.copyWith(rails: {PaymentRail.googlePlay}));
        await pumpPage(
          tester,
          withBloc(b, const CheckoutPage(productId: 'dia_1199')),
          size: size,
        );
        expect(
          find.text('Pay with your Google Play payment methods'),
          findsOneWidget,
        );
        expect(find.textContaining('Razorpay'), findsNothing);
      });

      testWidgets('alternative chosen in Play → state sheet → continue', (
        tester,
      ) async {
        final b = _Bloc();
        whenListen(
          b,
          Stream.fromIterable([
            ready.copyWith(
              status: PurchaseStatus.choosingBillingState,
              pendingAlternative: alternative,
              billingState: 'KERALA',
            ),
          ]),
          initialState: ready,
        );
        await pumpPage(
          tester,
          withBloc(b, const CheckoutPage(productId: 'dia_1199')),
          size: size,
        );
        // The processing spinner never settles: pump the sheet animation.
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 500));
        expect(find.text('Your state'), findsOneWidget);
        await tester.tap(find.text('Continue to payment'));
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 500));
        verify(
          () => b.add(const PurchaseBillingStateSelected('KERALA')),
        ).called(1);
      });

      testWidgets('W03 failure banner; W04 processing', (tester) async {
        final b = _Bloc();
        when(() => b.state).thenReturn(
          ready.copyWith(
            status: PurchaseStatus.failed,
            failure: const ServerFailure(code: 'too_many_orders'),
          ),
        );
        await pumpPage(
          tester,
          withBloc(b, const CheckoutPage(productId: 'dia_1199')),
          size: size,
        );
        expect(
          find.textContaining('Too many checkout attempts'),
          findsOneWidget,
        );

        final p = _Bloc();
        when(() => p.state).thenReturn(
          ready.copyWith(status: PurchaseStatus.confirming, order: order()),
        );
        await pumpPage(
          tester,
          withBloc(p, const CheckoutPage(productId: 'dia_1199')),
          size: size,
        );
        expect(find.text('Confirming your payment'), findsOneWidget);
        expect(find.textContaining('Order dsh_1'), findsOneWidget);
      });

      testWidgets('W03 navigates to the result when the flow completes', (
        tester,
      ) async {
        final b = _Bloc();
        const result = PaymentResult(
          rail: PaymentRail.razorpay,
          outcome: PaymentOutcome.success,
          orderId: 'dsh_1',
          productId: 'dia_1199',
          diamondsCredited: 54000,
        );
        whenListen(
          b,
          Stream.fromIterable([
            ready.copyWith(status: PurchaseStatus.completed, result: result),
          ]),
          initialState: ready,
        );
        await pumpPage(
          tester,
          withBloc(b, const CheckoutPage(productId: 'dia_1199')),
          size: size,
        );
        await tester.pumpAndSettle();
        expect(find.text('route:/wallet/payment/dsh_1'), findsOneWidget);
      });

      Future<void> pumpResult(WidgetTester tester, PaymentResultState s) async {
        final c = _ResultCubit();
        when(() => c.state).thenReturn(s);
        when(c.load).thenAnswer((_) async {});
        when(c.recheck).thenAnswer((_) async {});
        await pumpPage(
          tester,
          BlocProvider<PaymentResultCubit>.value(
            value: c,
            child: const PaymentResultPage(),
          ),
          size: size,
        );
      }

      testWidgets('W05 success shows server-credited Diamonds', (tester) async {
        await pumpResult(
          tester,
          const PaymentResultLoaded(
            PaymentResult(
              rail: PaymentRail.razorpay,
              outcome: PaymentOutcome.success,
              orderId: 'p1',
              productId: 'dia_1199',
              diamondsCredited: 54000,
              amountPaise: 119900,
            ),
          ),
        );
        expect(find.text('+54,000'), findsOneWidget);
        expect(find.text('Start a call'), findsOneWidget);
        await tester.ensureVisible(find.text('Back to wallet'));
        await tester.pump();
        await tester.tap(find.text('Back to wallet'));
        await tester.pumpAndSettle();
        expect(find.text('route:/wallet'), findsOneWidget);
      });

      testWidgets('W06 failure: reason, try again, other method, support', (
        tester,
      ) async {
        await pumpResult(
          tester,
          const PaymentResultLoaded(
            PaymentResult(
              rail: PaymentRail.razorpay,
              outcome: PaymentOutcome.failed,
              orderId: 'dsh_1',
              productId: 'dia_1199',
              amountPaise: 119900,
              failureCode: 'payment_expired',
            ),
          ),
        );
        expect(find.textContaining('expired'), findsOneWidget);
        expect(find.text('Use another method'), findsOneWidget);
        expect(find.textContaining('Reference dsh_1'), findsOneWidget);
        await tester.ensureVisible(find.text('Try again · ₹1,199'));
        await tester.pump();
        await tester.tap(find.text('Try again · ₹1,199'));
        await tester.pumpAndSettle();
        expect(
          find.text('route:/wallet/checkout/dia_1199?rail=razorpay'),
          findsOneWidget,
        );
      });

      testWidgets('W07 pending with check again; load error', (tester) async {
        await pumpResult(
          tester,
          const PaymentResultLoaded(
            PaymentResult(
              rail: PaymentRail.razorpay,
              outcome: PaymentOutcome.pending,
              orderId: 'dsh_1',
              productId: 'dia_1199',
              diamonds: 54000,
              amountPaise: 119900,
            ),
          ),
        );
        expect(find.text('Confirming your payment'), findsOneWidget);
        expect(find.text('Pending'), findsOneWidget);
        expect(find.text('Check again'), findsOneWidget);
        expect(tester.takeException(), isNull);

        await pumpResult(tester, const PaymentResultFailed(NotFoundFailure()));
        expect(find.text("We couldn't load this payment"), findsOneWidget);
      });

      testWidgets('purchase history shows server rows and refunds', (
        tester,
      ) async {
        final c = _HistoryCubit();
        when(() => c.state).thenReturn(
          PurchaseHistoryState(
            loading: false,
            items: [
              PurchaseHistoryItem(
                purchaseId: 'p1',
                productId: 'dia_1199',
                diamonds: 54000,
                pricePaise: 119900,
                rail: 'razorpay',
                state: 'credited',
                orderId: 'dsh_1',
                createdAt: DateTime.utc(2026, 11, 30),
                refundState: 'none',
              ),
              PurchaseHistoryItem(
                purchaseId: 'p2',
                productId: 'dia_99',
                diamonds: 4000,
                pricePaise: 9900,
                rail: 'razorpay',
                state: 'reversed',
                createdAt: DateTime.utc(2026, 11, 29),
                refundState: 'full',
              ),
            ],
          ),
        );
        when(c.refresh).thenAnswer((_) async {});
        await pumpPage(
          tester,
          BlocProvider<PurchaseHistoryCubit>.value(
            value: c,
            child: const PurchaseHistoryPage(),
          ),
          size: size,
        );
        expect(find.text('54,000 Diamonds'), findsOneWidget);
        expect(find.text('Added'), findsOneWidget);
        expect(find.text('Refunded'), findsOneWidget);
      });
    });
  }
}

/// A CurrencyAmount's text: the amount, after its inline glyph (UI/UX pass:
/// the glyph is now an inline span so the amount can wrap).
RegExp amount(String text) => RegExp('^\uFFFC?${RegExp.escape(text)}\$');
