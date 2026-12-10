import 'package:dashuri_design_system/dashuri_design_system.dart';
import 'package:dashuri_navigation/dashuri_navigation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_bloc/flutter_bloc.dart';

import '../../application/host_rate_cubit.dart';
import '../../domain/entities/host_earnings.dart';
import '../widgets/host_copy.dart';
import '../widgets/host_widgets.dart';

/// H10 your price (RoutePaths.hostRate). Economy V2 (10 Dec 2026): the level
/// sets the price; this page shows it and the level ladder.
class HostRatePage extends StatelessWidget {
  const HostRatePage({super.key, this.fromApplication = false});

  /// Part of FL04: Continue goes on to the review screen (H07).
  final bool fromApplication;

  /// The call to action for hosts who are not verified yet.
  static const verificationCta =
      'Get the Verified Host badge and take calls without a limit.';

  @override
  Widget build(BuildContext context) =>
      BlocBuilder<HostRateCubit, HostRateState>(
        builder: (context, state) {
          final cubit = context.read<HostRateCubit>();
          return Scaffold(
            appBar: AppBar(
              title: const Text('Your price'),
              bottom: fromApplication ? const HostStepProgress(step: 5) : null,
            ),
            body: switch (state.status) {
              HostRateStatus.loading => const LoadingView(),
              HostRateStatus.loadFailed => ErrorStateView(
                title: "Couldn't load your price",
                message: hostFailureMessage(state.failure!),
                onRetry: cubit.load,
              ),
              HostRateStatus.ready => _PriceView(state: state),
            },
            bottomNavigationBar:
                fromApplication && state.status == HostRateStatus.ready
                ? HostBottomBar(
                    children: [
                      PrimaryButton(
                        label: 'Continue',
                        onPressed: () =>
                            context.go(RoutePaths.hostVerification),
                      ),
                    ],
                  )
                : null,
          );
        },
      );
}

class _PriceView extends StatelessWidget {
  const _PriceView({required this.state});

  final HostRateState state;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final muted = theme.textTheme.bodySmall?.copyWith(
      color: theme.colorScheme.onSurfaceVariant,
    );
    final beans = state.beansPerMinute;
    final paisePerMin = BeanRules.beansToPaise(beans);
    final level = state.level ?? 1;
    final top = BeanRules.levelPrices.length;
    return HostFormBody(
      children: [
        Text(
          'Your level sets your price. Customers pay it in Diamonds for '
          "every second you're on a call.",
          style: theme.textTheme.bodyLarge?.copyWith(
            color: theme.colorScheme.onSurfaceVariant,
          ),
          textAlign: TextAlign.center,
        ),
        const SizedBox(height: DashuriTokens.space6),
        Center(
          child: FittedBox(
            child: CurrencyAmount.diamonds(
              state.rate,
              style: theme.textTheme.displayMedium?.copyWith(
                fontWeight: FontWeight.w800,
                fontFamily: theme.textTheme.titleLarge?.fontFamily,
              ),
            ),
          ),
        ),
        Text(
          'DIAMONDS / MINUTE · LEVEL $level',
          textAlign: TextAlign.center,
          style: theme.textTheme.labelMedium?.copyWith(
            color: theme.colorScheme.onSurfaceVariant,
          ),
        ),
        const SizedBox(height: DashuriTokens.space5),
        BeansHeroCard(
          label: 'You earn',
          beans: beans,
          suffix: 'Beans / min',
          trailing: '${HostFormat.approxRupees(paisePerMin)}/min',
          caption:
              '${HostFormat.approxRupees(paisePerMin * 60)} for every hour on calls '
              '(approximate)',
        ),
        const SizedBox(height: DashuriTokens.space4),
        HostCard(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Text('Price by level', style: theme.textTheme.titleMedium),
              const SizedBox(height: DashuriTokens.space2),
              for (var i = 0; i < top; i++)
                Padding(
                  padding: const EdgeInsets.symmetric(vertical: 4),
                  child: LabelValueRow(
                    label: Text(
                      i == top - 1
                          ? 'Level ${i + 1} and above'
                          : 'Level ${i + 1}',
                      style: (i + 1 == level || (i == top - 1 && level > top))
                          ? theme.textTheme.bodyMedium?.copyWith(
                              fontWeight: FontWeight.w700,
                            )
                          : theme.textTheme.bodyMedium,
                    ),
                    value: Text(
                      '${DashuriFormat.count(BeanRules.levelPrices[i])} / min'
                      ' · ${DashuriFormat.count(BeanRules.beansPerMinute(BeanRules.levelPrices[i]))} Beans',
                      style: muted,
                    ),
                  ),
                ),
            ],
          ),
        ),
        const SizedBox(height: DashuriTokens.space4),
        HostNotice(
          icon: Icons.trending_up_rounded,
          message: state.nextLevelRate == null
              ? 'You are at the top price.'
              : 'Level up to earn more: the next level pays '
                    '${DashuriFormat.count(state.nextLevelRate!)} Diamonds per minute.',
        ),
        if (!state.isVerified) ...[
          const SizedBox(height: DashuriTokens.space4),
          VerifiedHostCta(
            onPressed: () => context.push(RoutePaths.hostVerifiedHost),
          ),
        ],
      ],
    );
  }
}

/// "Get the Verified Host badge and take calls without a limit."
class VerifiedHostCta extends StatelessWidget {
  const VerifiedHostCta({required this.onPressed, super.key});

  final VoidCallback onPressed;

  @override
  Widget build(BuildContext context) => HostCard(
    child: Row(
      children: [
        const VerifiedHostBadge(compact: true, size: 28),
        const SizedBox(width: DashuriTokens.space3),
        const Expanded(child: Text(HostRatePage.verificationCta)),
        TextButton(onPressed: onPressed, child: const Text('Start')),
      ],
    ),
  );
}
