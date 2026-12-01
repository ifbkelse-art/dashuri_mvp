import 'dart:async';

import 'package:dashuri_core/dashuri_core.dart';
import 'package:feature_chat/feature_chat.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:mocktail/mocktail.dart';

import '../helpers/fixtures.dart';

class _ListConv extends Mock implements ListConversations {}

class _Hints extends Mock implements WatchChatHints {}

Conversation _conv(String id, int unread) => Conversation(
  id: id,
  peerUserId: 'p$id',
  peerDisplayName: 'Peer $id',
  lastMessagePreview: 'hi',
  unreadCount: unread,
  updatedAt: t0,
);

void main() {
  late _ListConv list;
  late _Hints hints;
  late StreamController<String> hintStream;

  setUpAll(() {
    registerFallbackValue(const PageRequest());
    registerFallbackValue(const NoInput());
  });
  setUp(() {
    list = _ListConv();
    hints = _Hints();
    hintStream = StreamController<String>.broadcast();
    when(() => hints(any())).thenAnswer((_) => hintStream.stream);
  });
  tearDown(() => hintStream.close());

  UnreadChatsCubit make() =>
      UnreadChatsCubit(list, hints, pollEvery: const Duration(hours: 1));

  test('starts at 0 and sums the unread messages of every chat', () async {
    when(() => list(any())).thenAnswer(
      (_) async =>
          Success(Page(items: [_conv('a', 2), _conv('b', 0), _conv('c', 3)])),
    );
    final c = make();
    expect(c.state, 0);
    await c.start();
    expect(c.state, 5);
    await c.close();
  });

  test('a chat.message hint refreshes the count', () async {
    var unread = 1;
    when(
      () => list(any()),
    ).thenAnswer((_) async => Success(Page(items: [_conv('a', unread)])));
    final c = make();
    await c.start();
    expect(c.state, 1);
    unread = 4;
    hintStream.add('a');
    await Future<void>.delayed(Duration.zero);
    await Future<void>.delayed(Duration.zero);
    expect(c.state, 4);
    await c.close();
  });

  test('reading a chat clears the badge on the next refresh', () async {
    var unread = 3;
    when(
      () => list(any()),
    ).thenAnswer((_) async => Success(Page(items: [_conv('a', unread)])));
    final c = make();
    await c.start();
    expect(c.state, 3);
    unread = 0;
    await c.refresh();
    expect(c.state, 0);
    await c.close();
  });

  test('a failed fetch keeps the last count', () async {
    var fail = false;
    when(() => list(any())).thenAnswer(
      (_) async => fail
          ? const Err(NetworkFailure())
          : Success(Page(items: [_conv('a', 2)])),
    );
    final c = make();
    await c.start();
    expect(c.state, 2);
    fail = true;
    await c.refresh();
    expect(c.state, 2);
    await c.close();
  });

  test('overlapping refreshes make one request', () async {
    final gate = Completer<void>();
    when(() => list(any())).thenAnswer((_) async {
      await gate.future;
      return Success(Page(items: [_conv('a', 1)]));
    });
    final c = make();
    final first = c.start();
    final second = c.refresh();
    gate.complete();
    await Future.wait([first, second]);
    verify(() => list(any())).called(1);
    await c.close();
  });
}
