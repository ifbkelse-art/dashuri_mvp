import 'package:dashuri_design_system/dashuri_design_system.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  const channel = MethodChannel('dashuri/secure_screen');
  final calls = <Object?>[];

  setUp(() {
    calls.clear();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(channel, (c) async {
          calls.add(c.arguments);
          return null;
        });
  });

  testWidgets('secures once for nested screens, releases after the last', (
    tester,
  ) async {
    Widget app({required bool outer, required bool inner}) => MaterialApp(
      home: outer
          ? SecureScreen(
              child: inner
                  ? const SecureScreen(child: Text('viewer'))
                  : const Text('profile'),
            )
          : const Text('wallet'),
    );

    await tester.pumpWidget(app(outer: true, inner: false));
    expect(calls, [true]);
    await tester.pumpWidget(app(outer: true, inner: true));
    await tester.pumpWidget(app(outer: true, inner: false));
    expect(calls, [true], reason: 'closing the viewer keeps the profile safe');
    expect(SecureScreen.activeCount, 1);
    await tester.pumpWidget(app(outer: false, inner: false));
    expect(calls, [true, false]);
    expect(SecureScreen.activeCount, 0);
  });

  testWidgets('no platform side (iOS) is harmless', (tester) async {
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(channel, null);
    await tester.pumpWidget(
      const MaterialApp(home: SecureScreen(child: Text('call'))),
    );
    expect(find.text('call'), findsOneWidget);
    await tester.pumpWidget(const MaterialApp(home: Text('done')));
    expect(SecureScreen.activeCount, 0);
  });
}
