import 'dart:async';

import 'package:dashuri_design_system/dashuri_design_system.dart';
import 'package:dashuri_navigation/dashuri_navigation.dart';
import 'package:feature_chat/feature_chat.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_bloc/flutter_bloc.dart';

/// One root tab of a role shell (FL06).
final class ShellTab {
  const ShellTab({
    required this.path,
    required this.label,
    required this.icon,
    required this.selectedIcon,
  });

  final String path;
  final String label;
  final IconData icon;
  final IconData selectedIcon;
}

const customerTabs = [
  ShellTab(
    path: RoutePaths.discovery,
    label: 'Discover',
    icon: Icons.explore_outlined,
    selectedIcon: Icons.explore,
  ),
  ShellTab(
    path: RoutePaths.conversations,
    label: 'Chats',
    icon: Icons.chat_bubble_outline,
    selectedIcon: Icons.chat_bubble,
  ),
  ShellTab(
    path: RoutePaths.wallet,
    label: 'Wallet',
    icon: Icons.diamond_outlined,
    selectedIcon: Icons.diamond,
  ),
  ShellTab(
    path: RoutePaths.myProfile,
    label: 'Profile',
    icon: Icons.account_circle_outlined,
    selectedIcon: Icons.account_circle,
  ),
];

/// EXPERIMENT — the Reels tab, inserted after Discover when Reels is on.
const reelsTab = ShellTab(
  path: RoutePaths.reels,
  label: 'Reels',
  icon: Icons.play_circle_outline,
  selectedIcon: Icons.play_circle,
);

/// The Reels tab of the host shell (after Home): a host who is online and
/// waiting for calls can watch Reels in the meantime. Same feed, host path.
const hostReelsTab = ShellTab(
  path: RoutePaths.hostReels,
  label: 'Reels',
  icon: Icons.play_circle_outline,
  selectedIcon: Icons.play_circle,
);

/// Customer tabs, with the Reels tab only when [reels] is true.
List<ShellTab> customerTabsFor({required bool reels}) => reels
    ? [customerTabs.first, reelsTab, ...customerTabs.skip(1)]
    : customerTabs;

const hostTabs = [
  ShellTab(
    path: RoutePaths.hostDashboard,
    label: 'Home',
    icon: Icons.home_outlined,
    selectedIcon: Icons.home,
  ),
  // Chats and the call history (two tabs inside the page), so an online
  // host can reply to messages while waiting for a call.
  ShellTab(
    path: RoutePaths.hostCalls,
    label: 'Chats',
    icon: Icons.chat_bubble_outline,
    selectedIcon: Icons.chat_bubble,
  ),
  ShellTab(
    path: RoutePaths.hostEarnings,
    label: 'Earnings',
    icon: Icons.savings_outlined,
    selectedIcon: Icons.savings,
  ),
  ShellTab(
    path: RoutePaths.hostProfileTab,
    label: 'Profile',
    icon: Icons.account_circle_outlined,
    selectedIcon: Icons.account_circle,
  ),
];

/// Host tabs, with the Reels tab (after Home) only when [reels] is true.
List<ShellTab> hostTabsFor({required bool reels}) =>
    reels ? [hostTabs.first, hostReelsTab, ...hostTabs.skip(1)] : hostTabs;

bool _under(String path, String root) =>
    path == root || path.startsWith('$root/');

/// The composed route table: two shells plus full-screen routes.
final class ComposedRoutes {
  const ComposedRoutes({
    required this.routes,
    required this.hostShellPaths,
    required this.missingTabs,
  });

  /// Full-screen routes first, then the customer and host shells.
  final List<RouteBase> routes;

  /// Full paths of every route inside the host shell.
  final Set<String> hostShellPaths;

  /// Tab paths no feature provided (shown as an error page, never a crash).
  final List<String> missingTabs;

  bool isHostShellLocation(String location) =>
      hostShellPaths.contains(location) ||
      hostTabs
          .where((t) => t.path != RoutePaths.hostDashboard)
          .any((t) => _under(location, t.path));
}

/// Collects tab routes by path from every [TabFeatureRoutes] feature and
/// places each in the branch whose tab path is its longest prefix. Tab
/// routes that fit no tab become full-screen routes. A tab nobody provides
/// gets an [ErrorStateView] page.
ComposedRoutes composeRoutes(
  List<FeatureRoutes> features, {
  bool reelsTab = false,
  UnreadChatsCubit Function()? unreadChats,
}) {
  final customer = customerTabsFor(reels: reelsTab);
  final host = hostTabsFor(reels: reelsTab);
  final allTabs = [...customer, ...host];
  final branchRoutes = {for (final t in allTabs) t.path: <RouteBase>[]};
  final fullScreen = <RouteBase>[];

  for (final feature in features) {
    if (feature is! TabFeatureRoutes) continue;
    for (final route in feature.tabRoutes) {
      final path = route is GoRoute ? route.path : null;
      final tab = path == null
          ? null
          : (allTabs.where((t) => _under(path, t.path)).toList()
                  ..sort((a, b) => b.path.length.compareTo(a.path.length)))
                .firstOrNull;
      (tab == null ? fullScreen : branchRoutes[tab.path]!).add(route);
    }
  }

  final tabPaths = <String>{
    for (final routes in branchRoutes.values)
      for (final r in routes)
        if (r is GoRoute) r.path,
  };
  for (final feature in features) {
    for (final route in feature.routes) {
      // A tab path registered again as full-screen would shadow the tab.
      if (route is GoRoute && tabPaths.contains(route.path)) continue;
      fullScreen.add(route);
    }
  }

  final missing = <String>[];
  StatefulShellBranch branch(ShellTab tab) {
    final routes = branchRoutes[tab.path]!;
    if (!routes.any((r) => r is GoRoute && r.path == tab.path)) {
      missing.add(tab.path);
      routes.insert(
        0,
        GoRoute(
          path: tab.path,
          builder: (context, state) => MissingTabPage(label: tab.label),
        ),
      );
    }
    return StatefulShellBranch(initialLocation: tab.path, routes: routes);
  }

  final customerShell = StatefulShellRoute.indexedStack(
    builder: (context, state, shell) => RoleShell(
      tabs: customer,
      shell: shell,
      location: state.uri.path,
      unreadChats: unreadChats,
    ),
    branches: [for (final t in customer) branch(t)],
  );
  final hostShell = StatefulShellRoute.indexedStack(
    builder: (context, state, shell) => RoleShell(
      tabs: host,
      shell: shell,
      location: state.uri.path,
      unreadChats: unreadChats,
    ),
    branches: [for (final t in host) branch(t)],
  );

  final hostPaths = <String>{};
  void collect(RouteBase r, String parent) {
    if (r is GoRoute) {
      final full = r.path.startsWith('/')
          ? r.path
          : '${parent == '/' ? '' : parent}/${r.path}';
      hostPaths.add(full);
      for (final c in r.routes) {
        collect(c, full);
      }
    }
  }

  for (final t in host) {
    for (final r in branchRoutes[t.path]!) {
      collect(r, '');
    }
  }

  return ComposedRoutes(
    routes: [...fullScreen, customerShell, hostShell],
    hostShellPaths: hostPaths,
    missingTabs: missing,
  );
}

/// The role shell around a [StatefulNavigationShell]: bottom bar on phones,
/// navigation rail on tablets ([AdaptiveShell]).
///
/// With [unreadChats], the Chats tab shows the number of unread messages. The
/// count refreshes when the app resumes and when the tab changes, as well as
/// on realtime hints and a slow poll inside the cubit.
class RoleShell extends StatefulWidget {
  const RoleShell({
    required this.tabs,
    required this.shell,
    this.location,
    this.unreadChats,
    super.key,
  });

  final List<ShellTab> tabs;
  final StatefulNavigationShell shell;

  /// The current route path; the see-through bar applies to the Reels feed
  /// itself, not to pages opened from it (a creator profile is a normal page).
  final String? location;

  /// Builds the unread-chats counter for the Chats tab; null = no badge.
  final UnreadChatsCubit Function()? unreadChats;

  @override
  State<RoleShell> createState() => _RoleShellState();
}

class _RoleShellState extends State<RoleShell> with WidgetsBindingObserver {
  UnreadChatsCubit? _unread;
  bool _exitDialogOpen = false;

  bool get _hasChatsTab => widget.tabs.any((t) => _isChatsTab(t.path));

  @override
  void initState() {
    super.initState();
    if (widget.unreadChats != null && _hasChatsTab) {
      _unread = widget.unreadChats!()..start();
      WidgetsBinding.instance.addObserver(this);
    }
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) _unread?.refresh();
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _unread?.close();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final unread = _unread;
    Widget shellFor(int chatsBadge) => AdaptiveShell(
      destinations: [
        for (final t in widget.tabs)
          ShellDestination(
            icon: t.icon,
            selectedIcon: t.selectedIcon,
            label: t.label,
            badgeCount: _isChatsTab(t.path) ? chatsBadge : 0,
          ),
      ],
      selectedIndex: widget.shell.currentIndex,
      onSelected: (i) {
        // Opening or leaving a tab re-reads the unread count.
        unread?.refresh();
        widget.shell.goBranch(
          i,
          initialLocation: i == widget.shell.currentIndex,
        );
      },
      // Reels is full-screen video: the bar goes transparent over it, but only
      // on the feed itself.
      overlayBar: _isReelsFeed(
        widget.tabs[widget.shell.currentIndex].path,
        widget.location,
      ),
      body: widget.shell,
    );
    // Back on another tab returns to the first one; on the first tab it asks
    // before leaving the app. Pages opened inside a tab still pop first.
    return PopScope(
      canPop: false,
      onPopInvokedWithResult: (didPop, _) {
        if (didPop) return;
        if (widget.shell.currentIndex != 0) {
          widget.shell.goBranch(0);
        } else {
          unawaited(_confirmExit());
        }
      },
      child: NotificationListener<NavigationNotification>(
        onNotification: _keepBackHandled,
        child: unread == null
            ? shellFor(0)
            : BlocBuilder<UnreadChatsCubit, int>(
                bloc: unread,
                builder: (context, count) => shellFor(count),
              ),
      ),
    );
  }

  /// With predictive back (Android 16, targetSdk 36) the system closes the app
  /// on Back unless the framework says it handles Back. Each tab has its own
  /// navigator, and a tab at its root reports "cannot pop", which would reach
  /// the platform and close the app from Reels, Chats, Wallet or Profile. The
  /// shell always handles Back itself (first tab, or the exit dialog), so it
  /// reports "handled" instead.
  bool _keepBackHandled(NavigationNotification notification) {
    if (notification.canHandlePop) return false;
    const NavigationNotification(canHandlePop: true).dispatch(context);
    return true;
  }
}

extension on _RoleShellState {
  Future<void> _confirmExit() async {
    if (_exitDialogOpen) return;
    _exitDialogOpen = true;
    final leave = await showConfirmDialog(
      context,
      title: 'Exit Dashuri?',
      message: 'You can come back any time.',
      confirmLabel: 'Exit',
    );
    _exitDialogOpen = false;
    if (leave) await exitApp();
  }
}

/// Closes the app (Android). Replaceable in tests.
@visibleForTesting
Future<void> Function() exitApp = SystemNavigator.pop;

/// The customer Chats tab, or the host Chats tab (Chats + Calls).
bool _isChatsTab(String path) =>
    path == RoutePaths.conversations || path == RoutePaths.hostCalls;

bool _isReelsFeed(String tabPath, String? location) =>
    (tabPath == RoutePaths.reels || tabPath == RoutePaths.hostReels) &&
    (location == null || location == tabPath);

/// Shown in a tab whose feature has not registered its page.
class MissingTabPage extends StatelessWidget {
  const MissingTabPage({required this.label, super.key});

  final String label;

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: Text(label)),
    body: ErrorStateView(
      title: '$label is not available yet',
      message: 'This section is not part of this build yet.',
    ),
  );
}
