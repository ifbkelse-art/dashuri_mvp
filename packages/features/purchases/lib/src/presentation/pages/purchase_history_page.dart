import 'package:dashuri_design_system/dashuri_design_system.dart';
import 'package:flutter/material.dart';
import 'package:flutter_bloc/flutter_bloc.dart';

import '../../application/purchase_history_cubit.dart';
import '../../domain/entities/purchase_history_item.dart';
import '../widgets/purchase_copy.dart';

/// Purchase history: every Diamond purchase the server recorded for this
/// account, newest first, with refunds shown. Server data only.
class PurchaseHistoryPage extends StatelessWidget {
  const PurchaseHistoryPage({super.key});

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('Purchase history')),
      body: SafeArea(
        top: false,
        child: BlocBuilder<PurchaseHistoryCubit, PurchaseHistoryState>(
          builder: (context, state) {
            final cubit = context.read<PurchaseHistoryCubit>();
            if (state.items.isEmpty && state.loading) {
              return const LoadingView();
            }
            if (state.items.isEmpty && state.failure != null) {
              return ErrorStateView(
                message: PurchaseCopy.failure(state.failure!),
                onRetry: cubit.refresh,
              );
            }
            if (state.items.isEmpty) {
              return const EmptyStateView(
                icon: Icons.receipt_long_outlined,
                title: 'No purchases yet',
                message: 'Diamond purchases will appear here.',
              );
            }
            return RefreshIndicator(
              onRefresh: cubit.refresh,
              child: ListView.separated(
                padding: const EdgeInsets.symmetric(
                  vertical: DashuriTokens.space3,
                ),
                itemCount: state.items.length + (state.hasMore ? 1 : 0),
                separatorBuilder: (_, _) => const Divider(height: 1),
                itemBuilder: (context, i) {
                  if (i == state.items.length) {
                    return Center(
                      child: TextButton(
                        onPressed: state.loading ? null : cubit.loadMore,
                        child: Text(state.loading ? 'Loading…' : 'Load more'),
                      ),
                    );
                  }
                  return ResponsiveCenter(child: _Row(item: state.items[i]));
                },
              ),
            );
          },
        ),
      ),
    );
  }
}

class _Row extends StatelessWidget {
  const _Row({required this.item});

  final PurchaseHistoryItem item;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final status = switch ((item.state, item.refundState)) {
      ('reversed', _) || (_, 'full') => 'Refunded',
      (_, 'partial') => 'Partly refunded',
      ('credited', _) => 'Added',
      ('pending', _) => 'Pending',
      _ => 'Not completed',
    };
    return ListTile(
      contentPadding: EdgeInsets.zero,
      leading: const DiamondIcon(size: 26),
      title: Text('${DashuriFormat.count(item.diamonds)} Diamonds'),
      subtitle: Text(
        '${MaterialLocalizations.of(context).formatMediumDate(item.createdAt.toLocal())}'
        '${item.orderId != null ? ' · ${item.orderId}' : ''}',
        style: theme.textTheme.bodySmall,
      ),
      trailing: Column(
        mainAxisAlignment: MainAxisAlignment.center,
        crossAxisAlignment: CrossAxisAlignment.end,
        children: [
          if (item.pricePaise != null)
            Text(
              DashuriFormat.rupees(item.pricePaise!),
              style: theme.textTheme.titleSmall,
            ),
          Text(status, style: theme.textTheme.bodySmall),
        ],
      ),
    );
  }
}
