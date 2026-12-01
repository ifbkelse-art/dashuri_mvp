import 'package:feature_video_call/feature_video_call.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('tracks open call screens by id, counting duplicates', () {
    final r = CallScreenRegistry();
    expect(r.anyOpen, isFalse);
    r
      ..opened('c1')
      ..opened('c1');
    expect(r.isOpen('c1'), isTrue);
    r.closed('c1');
    expect(r.isOpen('c1'), isTrue, reason: 'one screen still open');
    r.closed('c1');
    expect(r.anyOpen, isFalse);
    r.closed('c1'); // extra close is harmless
    expect(r.anyOpen, isFalse);
  });

  testWidgets('CallScreenPresence registers while mounted', (t) async {
    final r = CallScreenRegistry();
    await t.pumpWidget(
      CallScreenPresence(callId: 'c1', registry: r, child: const SizedBox()),
    );
    expect(r.isOpen('c1'), isTrue);
    await t.pumpWidget(const SizedBox());
    expect(r.anyOpen, isFalse);
  });
}
