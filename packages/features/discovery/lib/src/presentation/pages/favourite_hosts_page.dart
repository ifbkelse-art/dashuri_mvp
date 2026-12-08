import 'package:dashuri_design_system/dashuri_design_system.dart';
import 'package:dashuri_navigation/dashuri_navigation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_bloc/flutter_bloc.dart';

import '../../application/favourite_hosts_cubit.dart';
import '../../domain/entities/host_card.dart';
import '../widgets/discovery_widgets.dart';

/// Saved hosts: online first, each with its online alert and a link to the
/// profile (call or message from there).
class FavouriteHostsPage extends StatelessWidget {
  const FavouriteHostsPage({super.key});

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: const Text('Saved hosts')),
    body: BlocConsumer<FavouriteHostsCubit, FavouriteHostsState>(
      listenWhen: (a, b) => b is FavouriteHostsLoaded && b.notice != null,
      listener: (context, s) => ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text((s as FavouriteHostsLoaded).notice!)),
      ),
      builder: (context, s) {
        final cubit = context.read<FavouriteHostsCubit>();
        return switch (s) {
          FavouriteHostsLoading() => const LoadingView(),
          FavouriteHostsFailed(:final failure) => ErrorStateView(
            title: "Couldn't load your saved hosts",
            message: discoveryFailureMessage(failure),
            onRetry: cubit.load,
          ),
          FavouriteHostsLoaded(:final items) when items.isEmpty =>
            const EmptyStateView(
              icon: Icons.favorite_border_rounded,
              title: 'No saved hosts yet',
              message:
                  'Tap the heart on a host’s profile to save them. We’ll '
                  'tell you when they come online, so you can call again.',
            ),
          FavouriteHostsLoaded(:final items) => RefreshIndicator(
            onRefresh: () => cubit.load(quiet: true),
            child: ListView(
              padding: const EdgeInsets.symmetric(
                vertical: DashuriTokens.space3,
              ),
              children: [
                ResponsiveCenter(
                  child: Text(
                    'We’ll tell you when a saved host comes online. They '
                    'never see who saved them.',
                    style: Theme.of(context).textTheme.bodyMedium?.copyWith(
                      color: Theme.of(context).colorScheme.onSurfaceVariant,
                    ),
                  ),
                ),
                const SizedBox(height: DashuriTokens.space2),
                for (final f in items)
                  ResponsiveCenter(
                    padding: EdgeInsets.zero,
                    child: _Row(fav: f),
                  ),
              ],
            ),
          ),
        };
      },
    ),
  );
}

class _Row extends StatelessWidget {
  const _Row({required this.fav});

  final FavouriteHost fav;

  @override
  Widget build(BuildContext context) {
    final cubit = context.read<FavouriteHostsCubit>();
    final h = fav.card;
    final (label, tone) = switch (h.status) {
      HostAvailability.available => ('Online now', StatusTone.online),
      HostAvailability.busy => ('In a call', StatusTone.busy),
      HostAvailability.offline => ('Offline', StatusTone.offline),
    };
    return ListTile(
      contentPadding: EdgeInsets.symmetric(horizontal: context.pageGutter),
      leading: UserAvatar(name: h.displayName, url: h.photoUrl),
      title: Text(h.displayName, maxLines: 1, overflow: TextOverflow.ellipsis),
      subtitle: Align(
        alignment: Alignment.centerLeft,
        // Narrow phones leave little room beside the two buttons.
        child: FittedBox(
          fit: BoxFit.scaleDown,
          child: StatusTag(label: label, tone: tone, dot: true),
        ),
      ),
      onTap: () => context.push(
        RoutePaths.withParams(RoutePaths.hostProfile, {'userId': h.userId}),
      ),
      trailing: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          IconButton(
            tooltip: fav.notify
                ? 'Stop alerts for ${h.displayName}'
                : 'Alert me when ${h.displayName} is online',
            isSelected: fav.notify,
            icon: const Icon(Icons.notifications_off_outlined),
            selectedIcon: const Icon(Icons.notifications_active_rounded),
            onPressed: () => cubit.setNotify(h.userId, notify: !fav.notify),
          ),
          IconButton(
            tooltip: 'Remove ${h.displayName}',
            icon: const Icon(Icons.favorite_rounded),
            color: Theme.of(context).colorScheme.primary,
            onPressed: () => cubit.remove(h.userId),
          ),
        ],
      ),
    );
  }
}
