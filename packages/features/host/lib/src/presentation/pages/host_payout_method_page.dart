import 'package:dashuri_design_system/dashuri_design_system.dart';
import 'package:dashuri_navigation/dashuri_navigation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_bloc/flutter_bloc.dart';

import '../../application/host_payout_method_cubit.dart';
import '../../domain/entities/payout_method.dart';
import '../widgets/host_copy.dart';
import '../widgets/host_widgets.dart';

/// H20 payout method (RoutePaths.hostPayoutMethod). Payouts are sent by UPI
/// to an id in the host's own name; finance checks the name before the first
/// payout (docs/payments/MANUAL_PAYOUTS.md). Before withdrawals open, the page
/// only explains the rules.
class HostPayoutMethodPage extends StatelessWidget {
  const HostPayoutMethodPage({super.key});

  @override
  Widget build(BuildContext context) =>
      BlocConsumer<HostPayoutMethodCubit, HostPayoutMethodState>(
        listenWhen: (a, b) =>
            (a.failure != b.failure && b.failure != null) ||
            (!a.justSaved && b.justSaved),
        listener: (context, state) {
          if (state.justSaved) {
            showHostSnack(context, 'UPI ID saved. We will check the name.');
          } else if (state.phase != PayoutMethodPhase.loadFailed) {
            showHostSnack(context, hostFailureMessage(state.failure!));
          }
        },
        builder: (context, state) {
          final cubit = context.read<HostPayoutMethodCubit>();
          final Widget body = switch (state.phase) {
            PayoutMethodPhase.loading => const LoadingView(),
            PayoutMethodPhase.loadFailed => ErrorStateView(
              title: "Couldn't load your payout method",
              message: hostFailureMessage(state.failure!),
              onRetry: cubit.load,
            ),
            PayoutMethodPhase.disabled => const _NotOpenYet(),
            PayoutMethodPhase.viewing => _Current(method: state.method),
            PayoutMethodPhase.editing ||
            PayoutMethodPhase.saving => _UpiForm(state: state),
          };
          return Scaffold(
            appBar: AppBar(title: const Text('Payout method')),
            body: body,
            bottomNavigationBar: switch (state.phase) {
              PayoutMethodPhase.viewing => HostBottomBar(
                children: [
                  PrimaryButton(
                    label: state.method == null
                        ? 'Add UPI ID'
                        : 'Change UPI ID',
                    onPressed: cubit.edit,
                  ),
                ],
              ),
              PayoutMethodPhase.disabled => HostBottomBar(
                children: [
                  OutlinedButton(
                    onPressed: () => context.go(RoutePaths.hostEarnings),
                    style: OutlinedButton.styleFrom(
                      minimumSize: const Size.fromHeight(
                        DashuriTokens.buttonHeight,
                      ),
                    ),
                    child: const Text('Back to earnings'),
                  ),
                ],
              ),
              _ => null,
            },
          );
        },
      );
}

const _ownNameNotice = HostNotice(
  icon: Icons.verified_user_outlined,
  message:
      "Payouts can only go to a UPI ID in your own name. We can't pay to "
      "family or friends' accounts. We'll check the name against your "
      'verified ID before the first payout.',
);

class _NotOpenYet extends StatelessWidget {
  const _NotOpenYet();

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return HostFormBody(
      children: [
        const SizedBox(height: DashuriTokens.space4),
        const HostHeroIcon(icon: Icons.account_balance_wallet_outlined),
        const SizedBox(height: DashuriTokens.space5),
        Text(
          'Available after payouts launch',
          style: theme.textTheme.displaySmall,
          textAlign: TextAlign.center,
        ),
        const SizedBox(height: DashuriTokens.space2),
        Text(
          "You'll be able to add your UPI ID here when withdrawals open. "
          'There is nothing to set up today, and your Beans keep growing in '
          'the meantime.',
          style: theme.textTheme.bodyMedium,
          textAlign: TextAlign.center,
        ),
        const SizedBox(height: DashuriTokens.space5),
        _ownNameNotice,
      ],
    );
  }
}

class _Current extends StatelessWidget {
  const _Current({required this.method});

  final PayoutMethod? method;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final m = method;
    return HostFormBody(
      children: [
        const SizedBox(height: DashuriTokens.space4),
        const HostHeroIcon(icon: Icons.account_balance_wallet_outlined),
        const SizedBox(height: DashuriTokens.space5),
        if (m == null) ...[
          Text(
            'Add your UPI ID',
            style: theme.textTheme.displaySmall,
            textAlign: TextAlign.center,
          ),
          const SizedBox(height: DashuriTokens.space2),
          Text(
            'Withdrawals are sent by UPI. Add the UPI ID you use in your '
            'payments app (for example name@oksbi).',
            style: theme.textTheme.bodyMedium,
            textAlign: TextAlign.center,
          ),
        ] else ...[
          Text(
            m.display,
            style: theme.textTheme.displaySmall,
            textAlign: TextAlign.center,
          ),
          const SizedBox(height: DashuriTokens.space1),
          Text(
            m.holderName,
            style: theme.textTheme.bodyMedium,
            textAlign: TextAlign.center,
          ),
          const SizedBox(height: DashuriTokens.space4),
          HostNotice(
            icon: m.verified
                ? Icons.check_circle_outline
                : m.rejected
                ? Icons.error_outline
                : Icons.hourglass_top_outlined,
            message: m.verified
                ? 'Verified. Your withdrawals will be sent to this UPI ID.'
                : m.rejected
                ? "We couldn't match the name on this UPI ID to your verified "
                      'ID. Add a UPI ID in your own name.'
                : "We're checking the name on this UPI ID. You can withdraw "
                      'once it is verified.',
          ),
        ],
        const SizedBox(height: DashuriTokens.space4),
        _ownNameNotice,
      ],
    );
  }
}

class _UpiForm extends StatefulWidget {
  const _UpiForm({required this.state});

  final HostPayoutMethodState state;

  @override
  State<_UpiForm> createState() => _UpiFormState();
}

class _UpiFormState extends State<_UpiForm> {
  final _name = TextEditingController();
  final _vpa = TextEditingController();

  @override
  void dispose() {
    _name.dispose();
    _vpa.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final cubit = context.read<HostPayoutMethodCubit>();
    final saving = widget.state.phase == PayoutMethodPhase.saving;
    return HostFormBody(
      children: [
        const SizedBox(height: DashuriTokens.space4),
        TextField(
          controller: _name,
          enabled: !saving,
          textCapitalization: TextCapitalization.words,
          autofillHints: const [AutofillHints.name],
          decoration: InputDecoration(
            labelText: 'Your full name (as in your bank)',
            errorText: widget.state.nameError
                ? 'Enter your name using letters only'
                : null,
          ),
        ),
        const SizedBox(height: DashuriTokens.space3),
        TextField(
          controller: _vpa,
          enabled: !saving,
          keyboardType: TextInputType.emailAddress,
          autocorrect: false,
          decoration: InputDecoration(
            labelText: 'UPI ID',
            hintText: 'name@oksbi',
            errorText: widget.state.vpaError
                ? 'Enter a UPI ID like name@oksbi'
                : null,
          ),
        ),
        const SizedBox(height: DashuriTokens.space4),
        _ownNameNotice,
        const SizedBox(height: DashuriTokens.space4),
        PrimaryButton(
          label: 'Save UPI ID',
          busy: saving,
          onPressed: saving
              ? null
              : () => cubit.save(holderName: _name.text, vpa: _vpa.text),
        ),
        const SizedBox(height: DashuriTokens.space2),
        TextButton(
          onPressed: saving ? null : cubit.cancel,
          child: const Text('Cancel'),
        ),
      ],
    );
  }
}
