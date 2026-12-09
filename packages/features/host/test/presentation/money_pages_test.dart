import 'package:dashuri_core/dashuri_core.dart';
import 'package:feature_host/feature_host.dart';
// ignore: implementation_imports
import 'package:feature_host/src/application/host_payout_method_cubit.dart';
// ignore: implementation_imports
import 'package:feature_host/src/data/datasources/host_payout_method_remote_data_source.dart';
// ignore: implementation_imports
import 'package:feature_host/src/domain/usecases/get_payout_method.dart';
// ignore: implementation_imports
import 'package:feature_host/src/domain/usecases/set_payout_method.dart';
import 'package:flutter/material.dart' hide Page;
import 'package:flutter_bloc/flutter_bloc.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mocktail/mocktail.dart';

import '../helpers.dart';

class _MockPayoutMethodSource extends Mock
    implements HostPayoutMethodRemoteDataSource {}

void main() {
  setUpAll(registerHostFallbacks);

  group('H14 earnings and H15 explainer', () {
    late MockGetEarnings getEarnings;
    setUp(() => getEarnings = MockGetEarnings());

    Widget page() => BlocProvider(
      create: (_) => HostEarningsCubit(getEarnings)..load(),
      child: const HostEarningsPage(),
    );

    for (final MapEntry(key: name, value: size) in testSizes.entries) {
      testWidgets('earnings render at $name', (tester) async {
        when(
          () => getEarnings(any()),
        ).thenAnswer((_) async => Success(sampleEarnings));
        await pumpHostPage(tester, page(), size: size);
        expect(find.textContaining(amount('2,10,750')), findsOneWidget);
        expect(find.text('Withdraw ₹621.50'), findsOneWidget);
        expect(find.text('ON HOLD · 7 DAYS'), findsOneWidget);
        expect(find.text('₹432.25'), findsOneWidget);
      });
    }

    testWidgets('withdraw opens the withdraw route', (tester) async {
      when(
        () => getEarnings(any()),
      ).thenAnswer((_) async => Success(sampleEarnings));
      await pumpHostPage(tester, page(), textScale: 1.3);
      await tester.ensureVisible(find.text('Withdraw ₹621.50'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Withdraw ₹621.50'));
      await tester.pumpAndSettle();
      expect(find.text('stub:/host/withdraw'), findsOneWidget);
    });

    // Phase 9 honesty fix: while withdrawals are not open there is no
    // Withdraw button and the balance is "available", not "withdrawable".
    testWidgets('payouts off: no Withdraw button, says so up front', (
      tester,
    ) async {
      when(
        () => getEarnings(any()),
      ).thenAnswer((_) async => Success(sampleEarnings));
      await pumpHostPage(
        tester,
        BlocProvider(
          create: (_) => HostEarningsCubit(getEarnings)..load(),
          child: const HostEarningsPage(payoutsEnabled: false),
        ),
        size: phone,
      );
      expect(find.textContaining('Withdraw ₹'), findsNothing);
      expect(find.text('WITHDRAWABLE'), findsNothing);
      expect(find.text('AVAILABLE'), findsOneWidget);
      expect(
        find.textContaining("Withdrawals aren't open yet"),
        findsOneWidget,
      );
      // Amounts are unchanged.
      expect(find.text('₹621.50'), findsOneWidget);
      await tester.tap(find.textContaining("Withdrawals aren't open yet"));
      await tester.pumpAndSettle();
      expect(find.text('stub:/host/withdraw'), findsOneWidget);
    });

    for (final size in [phone, tablet]) {
      testWidgets('error at $size', (tester) async {
        when(
          () => getEarnings(any()),
        ).thenAnswer((_) async => const Err(NetworkFailure()));
        await pumpHostPage(tester, page(), size: size);
        expect(find.text('Try again'), findsOneWidget);
      });

      testWidgets('explainer calculator at $size', (tester) async {
        await pumpHostPage(tester, const BeansExplainerPage(), size: size);
        expect(find.text('≈ ₹500'), findsOneWidget);
        await tester.enterText(find.byType(TextField), '124300');
        await tester.pump();
        expect(find.text('≈ ₹621.50'), findsOneWidget);
      });
    }
  });

  group('H16–H18, H21, H25 withdraw', () {
    late MockGetEarnings getEarnings;
    late MockRequestWithdrawal request;
    setUp(() {
      getEarnings = MockGetEarnings();
      request = MockRequestWithdrawal();
      when(
        () => getEarnings(any()),
      ).thenAnswer((_) async => Success(sampleEarnings));
    });

    Widget page() => BlocProvider(
      create: (_) => HostWithdrawCubit(getEarnings, request)..load(),
      child: const HostWithdrawPage(),
    );

    Future<void> confirm(WidgetTester tester) async {
      await tester.tap(find.text('Withdraw ₹621.50'));
      await tester.pumpAndSettle();
      expect(find.text('Confirm withdrawal'), findsWidgets);
      final button = find.widgetWithText(FilledButton, 'Confirm withdrawal');
      // The sheet is taller now (tax and net rows), so scroll to the button.
      await tester.ensureVisible(button);
      await tester.pumpAndSettle();
      await tester.tap(button);
      await tester.pumpAndSettle();
    }

    for (final MapEntry(key: name, value: size) in testSizes.entries) {
      testWidgets('form renders at $name', (tester) async {
        await pumpHostPage(tester, page(), size: size);
        expect(find.text('≈ ₹621.50'), findsOneWidget);
        expect(find.text('Max'), findsOneWidget);
        // Checklist (A). No status use cases wired here, so both
        // requirements are neutral. No tax rows: hosts get the full amount.
        expect(find.text('Before you withdraw'), findsOneWidget);
        expect(find.text('Verified Host'), findsOneWidget);
        expect(find.text('Payout method'), findsOneWidget);
        expect(find.text('Tax (TDS)'), findsNothing);
        // Processing fee 5% of ₹621.50 = ₹31.07, so the host receives ₹590.43.
        expect(find.text('Processing fee (5%)'), findsOneWidget);
        expect(find.text('− ≈ ₹31.07'), findsOneWidget);
        expect(find.text('≈ ₹590.43'), findsOneWidget);
      });
    }

    testWidgets('confirm → requested (H18)', (tester) async {
      when(
        () => request(any()),
      ).thenAnswer((_) async => Success(sampleWithdrawal));
      await pumpHostPage(tester, page(), textScale: 1.3);
      await confirm(tester);
      expect(find.text('Withdrawal requested'), findsOneWidget);
    });

    for (final size in [phone, tablet]) {
      testWidgets('503 payouts_not_enabled shows H21 at $size', (tester) async {
        when(() => request(any())).thenAnswer(
          (_) async => const Err(ServerFailure(code: 'payouts_not_enabled')),
        );
        await pumpHostPage(tester, page(), size: size);
        await confirm(tester);
        expect(find.text('Withdrawals are coming soon'), findsOneWidget);
      });

      testWidgets('below minimum shows H25 at $size', (tester) async {
        when(
          () => getEarnings(any()),
        ).thenAnswer((_) async => const Success(lowEarnings));
        await pumpHostPage(tester, page(), size: size);
        expect(
          find.textContaining('Minimum withdrawal is ₹500'),
          findsOneWidget,
        );
        expect(find.text('86%'), findsOneWidget);
        final button = find.widgetWithText(FilledButton, 'Withdraw');
        expect(tester.widget<FilledButton>(button).onPressed, isNull);
      });

      testWidgets('error at $size', (tester) async {
        when(
          () => getEarnings(any()),
        ).thenAnswer((_) async => const Err(NetworkFailure()));
        await pumpHostPage(tester, page(), size: size);
        expect(find.text('Try again'), findsOneWidget);
      });
    }

    testWidgets('amount below minimum disables the button', (tester) async {
      await pumpHostPage(tester, page());
      await tester.enterText(find.byType(TextField), '5000');
      await tester.pump();
      expect(
        find.text('The minimum is 1,00,000 Beans (₹500).'),
        findsOneWidget,
      );
    });

    testWidgets('insufficient beans reports and refreshes', (tester) async {
      when(() => request(any())).thenAnswer(
        (_) async => const Err(
          BusinessRuleFailure(code: 'insufficient_available_beans'),
        ),
      );
      await pumpHostPage(tester, page());
      await confirm(tester);
      expect(find.textContaining("don't have that many"), findsOneWidget);
    });
  });

  group('H19 payout history and H20 payout method', () {
    late MockListWithdrawals list;
    setUp(() => list = MockListWithdrawals());

    Widget page() => BlocProvider(
      create: (_) => HostPayoutsCubit(list)..load(),
      child: const HostPayoutHistoryPage(),
    );

    for (final MapEntry(key: name, value: size) in testSizes.entries) {
      testWidgets('history renders at $name', (tester) async {
        when(() => list(any())).thenAnswer(
          (_) async => Success(
            Page(
              items: [
                sampleWithdrawal,
                Withdrawal(
                  id: 'w2',
                  beans: 200000,
                  amountPaise: 100000,
                  status: WithdrawalStatuses.failed,
                  requestedAt: DateTime.utc(2026, 10, 26),
                  paidAt: null,
                ),
              ],
            ),
          ),
        );
        await pumpHostPage(tester, page(), size: size);
        expect(find.text('Requested'), findsOneWidget);
        expect(find.text('Failed · returned'), findsOneWidget);
      });

      testWidgets(
        'payout method page at $name has no form before payouts open',
        (tester) async {
          await pumpHostPage(
            tester,
            BlocProvider(
              create: (_) => HostPayoutMethodCubit(
                GetPayoutMethod(_MockPayoutMethodSource()),
                SetPayoutMethod(_MockPayoutMethodSource()),
                payoutsEnabled: false,
              )..load(),
              child: const HostPayoutMethodPage(),
            ),
            size: size,
          );
          expect(find.text('Available after payouts launch'), findsOneWidget);
          expect(find.byType(TextField), findsNothing);
        },
      );

      testWidgets('payout method page at $name adds a UPI ID', (tester) async {
        final source = _MockPayoutMethodSource();
        when(source.get).thenAnswer((_) async => const Success(null));
        await pumpHostPage(
          tester,
          BlocProvider(
            create: (_) => HostPayoutMethodCubit(
              GetPayoutMethod(source),
              SetPayoutMethod(source),
            )..load(),
            child: const HostPayoutMethodPage(),
          ),
          size: size,
        );
        expect(find.text('Add a payout method'), findsOneWidget);
        await tester.tap(find.text('Add payout method'));
        await tester.pumpAndSettle();
        expect(find.byType(TextField), findsNWidgets(2));
        expect(find.text('Save UPI ID'), findsOneWidget);
        await tester.tap(find.text('Bank account'));
        await tester.pumpAndSettle();
        expect(find.text('IFSC'), findsOneWidget);
        expect(find.text('Account number again'), findsOneWidget);
      });
    }

    for (final size in [phone, tablet]) {
      testWidgets('empty and error at $size', (tester) async {
        when(
          () => list(any()),
        ).thenAnswer((_) async => const Success(Page<Withdrawal>(items: [])));
        await pumpHostPage(tester, page(), size: size);
        expect(find.text('No withdrawals yet'), findsOneWidget);
        when(
          () => list(any()),
        ).thenAnswer((_) async => const Err(NetworkFailure()));
        await pumpHostPage(tester, page(), size: size);
        expect(find.text('Try again'), findsOneWidget);
      });
    }
  });
}

/// A CurrencyAmount's text: the amount, after its inline glyph (UI/UX pass:
/// the glyph is now an inline span so the amount can wrap).
RegExp amount(String text) => RegExp('^\uFFFC?${RegExp.escape(text)}\$');
