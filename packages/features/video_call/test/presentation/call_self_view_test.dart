// The self-view tile must never cover the top bar (name, timer, pills,
// low-balance banner) or the controls. Bug of 8 Dec 2026: the banner made
// the top bar taller than the tile's fixed inset, so the timer and the
// self-view collided.

import 'package:bloc_test/bloc_test.dart';
import 'package:dashuri_design_system/dashuri_design_system.dart';
import 'package:feature_video_call/feature_video_call.dart';
import 'package:feature_video_call/src/presentation/widgets/call_widgets.dart';
import 'package:flutter/material.dart';
import 'package:flutter_bloc/flutter_bloc.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mocktail/mocktail.dart';

import '../helpers.dart';
import '../layout_audit.dart';

class _Call extends MockBloc<CallBlocEvent, CallState> implements CallBloc {}

final _tile = find
    .ancestor(of: find.text('local-video'), matching: find.byType(ClipRRect))
    .first;

/// The visible part of the top bar (it scrolls when it is capped).
final _topBar = find
    .ancestor(
      of: find.text('Video call'),
      matching: find.byType(SingleChildScrollView),
    )
    .first;

CallState _state({int? lowBalance}) {
  final now = DateTime.now().toUtc();
  return CallState(
    status: CallUiStatus.active,
    mediaJoined: true,
    lowBalanceSecondsRemaining: lowBalance,
    session: session(
      startedAt: now.subtract(const Duration(seconds: 30)),
      moderationEnds: now.add(const Duration(minutes: 2)),
    ),
  );
}

Future<void> _pump(WidgetTester t, CallBloc bloc, double scale) async {
  DashuriText.useGoogleFonts = false;
  await t.pumpWidget(
    MaterialApp(
      builder: (context, child) => MediaQuery(
        data: MediaQuery.of(
          context,
        ).copyWith(textScaler: TextScaler.linear(scale)),
        child: child!,
      ),
      home: BlocProvider<CallBloc>.value(
        value: bloc,
        child: const CallPage(views: FakeViews(), manageSystemUi: false),
      ),
    ),
  );
  // The tile moves with an animation.
  await t.pump();
  await t.pump(const Duration(seconds: 1));
}

void _expectClear(WidgetTester t) {
  final tile = t.getRect(_tile);
  expect(
    tile.overlaps(t.getRect(_topBar)),
    isFalse,
    reason: 'self-view $tile covers the top bar ${t.getRect(_topBar)}',
  );
  final controls = t.getRect(find.byTooltip('End call'));
  expect(
    tile.overlaps(controls),
    isFalse,
    reason: 'self-view $tile covers End call $controls',
  );
  expectReachable(t, _tile);
}

void main() {
  for (final MapEntry(key: name, value: size) in auditSizes.entries) {
    for (final scale in auditTextScales) {
      testWidgets('self-view stays clear: $name, text x$scale', (t) async {
        setWindow(t, size);
        for (final lowBalance in [null, 30]) {
          final bloc = _Call();
          when(() => bloc.state).thenReturn(_state(lowBalance: lowBalance));
          await _pump(t, bloc, scale);
          _expectClear(t);
          await t.pumpWidget(const SizedBox());
        }
      });
    }
  }

  testWidgets('self-view moves down when the low-balance banner appears', (
    t,
  ) async {
    setWindow(t, const Size(390, 844));
    final bloc = _Call();
    whenListen(
      bloc,
      Stream.fromFuture(
        Future.delayed(
          const Duration(seconds: 3),
          () => _state(lowBalance: 30),
        ),
      ),
      initialState: _state(),
    );
    await _pump(t, bloc, 1);
    final before = t.getRect(_tile);
    await t.pump(const Duration(seconds: 3));
    await t.pump();
    await t.pump(const Duration(seconds: 1));
    expect(find.textContaining('seconds of talk time left'), findsOneWidget);
    expect(t.getRect(_tile).top, greaterThan(before.top));
    _expectClear(t);
  });

  testWidgets('a bottom-corner self-view stays above the controls', (t) async {
    setWindow(t, const Size(390, 844));
    final bloc = _Call();
    when(() => bloc.state).thenReturn(_state(lowBalance: 30));
    await _pump(t, bloc, 1);
    await t.drag(find.byType(DraggableCornerTile), const Offset(-300, 600));
    await t.pump();
    await t.pump(const Duration(seconds: 1));
    expect(t.getCenter(_tile).dy, greaterThan(844 / 2));
    _expectClear(t);
  });
}
