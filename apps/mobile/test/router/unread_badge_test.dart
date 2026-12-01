import 'dart:async';

import 'package:dashuri_core/dashuri_core.dart';
import 'package:dashuri_design_system/dashuri_design_system.dart';
import 'package:dashuri_mobile/app/router/role_shells.dart';
import 'package:dashuri_navigation/dashuri_navigation.dart';
import 'package:feature_chat/feature_chat.dart';
import 'package:flutter/material.dart' hide Page;
import 'package:flutter_test/flutter_test.dart';

/// Serves a changeable unread total, and a hint stream the test can fire.
final class _FakeList implements ListConversations {
  int unread = 0;

  @override
  Future<Result<Page<Conversation>>> call(PageRequest input) async => Success(
    Page(
      items: [
        Conversation(
          id: 'c1',
          peerUserId: 'p1',
          peerDisplayName: 'Stella',
          lastMessagePreview: 'hi',
          unreadCount: unread,
          updatedAt: DateTime.utc(2026, 12, 2),
        ),
      ],
    ),
  );
}

final class _FakeHints implements WatchChatHints {
  // ignore: close_sinks, closed by the tests' addTearDown.
  final controller = StreamController<String>.broadcast();

  @override
  Stream<String> call(NoInput input) => controller.stream;
}

final class _Tabs implements TabFeatureRoutes {
  const _Tabs();

  @override
  List<RouteBase> get tabRoutes => [
    GoRoute(
      path: RoutePaths.discovery,
      builder: (_, _) => const Text('DISCOVER'),
    ),
    GoRoute(
      path: RoutePaths.conversations,
      builder: (_, _) => const Text('CHATS'),
    ),
    GoRoute(path: RoutePaths.wallet, builder: (_, _) => const Text('WALLET')),
    GoRoute(
      path: RoutePaths.myProfile,
      builder: (_, _) => const Text('PROFILE'),
    ),
  ];

  @override
  List<RouteBase> get routes => const [];
}

void main() {
  testWidgets('the Chats tab shows the unread count and clears it', (t) async {
    DashuriText.useGoogleFonts = false;
    t.view
      ..physicalSize = const Size(390, 844)
      ..devicePixelRatio = 1;
    addTearDown(t.view.reset);

    final list = _FakeList()..unread = 3;
    final hints = _FakeHints();
    addTearDown(hints.controller.close);

    final router = GoRouter(
      initialLocation: RoutePaths.discovery,
      routes: composeRoutes(
        const [_Tabs()],
        unreadChats: () =>
            UnreadChatsCubit(list, hints, pollEvery: const Duration(hours: 1)),
      ).routes,
    );
    addTearDown(router.dispose);
    await t.pumpWidget(
      MaterialApp.router(theme: DashuriTheme.light(), routerConfig: router),
    );
    await t.pumpAndSettle();

    // 3 unread: a badge on the Chats tab, on every tab.
    expect(find.byType(Badge), findsOneWidget);
    expect(
      find.descendant(of: find.byType(Badge), matching: find.text('3')),
      findsOneWidget,
    );

    // A new message arrives: the realtime hint raises the count.
    list.unread = 5;
    hints.controller.add('c1');
    await t.pumpAndSettle();
    expect(
      find.descendant(of: find.byType(Badge), matching: find.text('5')),
      findsOneWidget,
    );

    // Everything is read: the badge disappears.
    list.unread = 0;
    hints.controller.add('c1');
    await t.pumpAndSettle();
    expect(find.byType(Badge), findsNothing);
  });

  testWidgets('without a counter there is no badge', (t) async {
    DashuriText.useGoogleFonts = false;
    t.view
      ..physicalSize = const Size(390, 844)
      ..devicePixelRatio = 1;
    addTearDown(t.view.reset);
    final router = GoRouter(
      initialLocation: RoutePaths.discovery,
      routes: composeRoutes(const [_Tabs()]).routes,
    );
    addTearDown(router.dispose);
    await t.pumpWidget(
      MaterialApp.router(theme: DashuriTheme.light(), routerConfig: router),
    );
    await t.pumpAndSettle();
    expect(find.byType(Badge), findsNothing);
  });
}
