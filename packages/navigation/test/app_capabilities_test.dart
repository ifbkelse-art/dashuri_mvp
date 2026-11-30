import 'package:dashuri_navigation/dashuri_navigation.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  Future<bool> canBuyUnder(
    WidgetTester tester,
    Widget Function(Widget) wrap,
  ) async {
    late bool seen;
    await tester.pumpWidget(
      wrap(
        Builder(
          builder: (context) {
            seen = AppCapabilities.canBuy(context);
            return const SizedBox();
          },
        ),
      ),
    );
    return seen;
  }

  testWidgets('store builds hide purchase entry points', (tester) async {
    expect(
      await canBuyUnder(
        tester,
        (c) => AppCapabilities(inAppPurchases: false, child: c),
      ),
      isFalse,
    );
    expect(
      await canBuyUnder(
        tester,
        (c) => AppCapabilities(inAppPurchases: true, child: c),
      ),
      isTrue,
    );
  });

  testWidgets('without a scope (feature tests) entry points show', (
    tester,
  ) async {
    expect(await canBuyUnder(tester, (c) => c), isTrue);
  });
}
