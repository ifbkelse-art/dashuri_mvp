import 'package:dashuri_design_system/dashuri_design_system.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  const channel = MethodChannel('dashuri/secure_screen');
  final calls = <String>[];

  setUp(() {
    calls.clear();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(channel, (c) async {
          calls.add('${c.method}:${c.arguments}');
          return null;
        });
  });

  testWidgets('keeps the screen on while shown, releases when closed', (
    tester,
  ) async {
    await tester.pumpWidget(
      const MaterialApp(home: KeepScreenOn(child: Text('call'))),
    );
    expect(calls, ['setKeepScreenOn:true']);
    expect(KeepScreenOn.activeCount, 1);
    await tester.pumpWidget(const MaterialApp(home: Text('summary')));
    expect(calls, ['setKeepScreenOn:true', 'setKeepScreenOn:false']);
    expect(KeepScreenOn.activeCount, 0);
  });

  testWidgets('no platform side (iOS) is harmless', (tester) async {
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(channel, null);
    await tester.pumpWidget(
      const MaterialApp(home: KeepScreenOn(child: Text('call'))),
    );
    expect(find.text('call'), findsOneWidget);
    await tester.pumpWidget(const MaterialApp(home: Text('done')));
    expect(KeepScreenOn.activeCount, 0);
  });
}
