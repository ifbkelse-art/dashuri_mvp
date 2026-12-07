import 'package:dashuri_design_system/dashuri_design_system.dart';
import 'package:dashuri_navigation/dashuri_navigation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_bloc/flutter_bloc.dart';

import '../../application/host_payout_method_cubit.dart';
import '../../domain/entities/payout_method.dart';
import '../widgets/host_copy.dart';
import '../widgets/host_widgets.dart';

/// H20 payout method (RoutePaths.hostPayoutMethod). Payouts go to a UPI id or
/// a bank account in the host's own name; finance checks the name before the first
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
            showHostSnack(context, 'Saved. We will check the name.');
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
            PayoutMethodPhase.saving => _MethodForm(state: state),
          };
          return Scaffold(
            appBar: AppBar(title: const Text('Payout method')),
            body: body,
            bottomNavigationBar: switch (state.phase) {
              PayoutMethodPhase.viewing => HostBottomBar(
                children: [
                  PrimaryButton(
                    label: state.method == null
                        ? 'Add payout method'
                        : 'Change payout method',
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
      'Payouts can only go to a UPI ID or bank account in your own name. We '
      "can't pay to family or friends' accounts. We check the name before "
      'the first payout.',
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
          "You'll be able to add a UPI ID or bank account here when "
          'withdrawals open. '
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
            'Add a payout method',
            style: theme.textTheme.displaySmall,
            textAlign: TextAlign.center,
          ),
          const SizedBox(height: DashuriTokens.space2),
          Text(
            'Withdrawals go to your UPI ID or your bank account. Add '
            'whichever you prefer.',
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
                ? 'Verified. Your withdrawals will be sent here.'
                : m.rejected
                ? "We couldn't confirm the name on this account. Add one in "
                      'your own name.'
                : "We're checking the name on this account. You can withdraw "
                      'once it is verified.',
          ),
        ],
        const SizedBox(height: DashuriTokens.space4),
        _ownNameNotice,
      ],
    );
  }
}

class _MethodForm extends StatefulWidget {
  const _MethodForm({required this.state});

  final HostPayoutMethodState state;

  @override
  State<_MethodForm> createState() => _MethodFormState();
}

class _MethodFormState extends State<_MethodForm> {
  final _name = TextEditingController();
  final _vpa = TextEditingController();
  final _account = TextEditingController();
  final _confirm = TextEditingController();
  final _ifsc = TextEditingController();
  bool _bank = false;

  @override
  void dispose() {
    for (final c in [_name, _vpa, _account, _confirm, _ifsc]) {
      c.dispose();
    }
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final cubit = context.read<HostPayoutMethodCubit>();
    final state = widget.state;
    final saving = state.phase == PayoutMethodPhase.saving;
    return HostFormBody(
      children: [
        const SizedBox(height: DashuriTokens.space4),
        SegmentedButton<bool>(
          segments: const [
            ButtonSegment(value: false, label: Text('UPI ID')),
            ButtonSegment(value: true, label: Text('Bank account')),
          ],
          selected: {_bank},
          showSelectedIcon: false,
          onSelectionChanged: saving
              ? null
              : (v) => setState(() => _bank = v.first),
        ),
        const SizedBox(height: DashuriTokens.space4),
        TextField(
          controller: _name,
          enabled: !saving,
          textCapitalization: TextCapitalization.words,
          autofillHints: const [AutofillHints.name],
          decoration: InputDecoration(
            labelText: 'Your full name (as in your bank)',
            errorText: state.nameError
                ? 'Enter your name using letters only'
                : null,
          ),
        ),
        const SizedBox(height: DashuriTokens.space3),
        if (_bank) ...[
          TextField(
            key: const ValueKey('account'),
            controller: _account,
            enabled: !saving,
            keyboardType: TextInputType.number,
            autocorrect: false,
            enableSuggestions: false,
            decoration: InputDecoration(
              labelText: 'Account number',
              errorText: state.accountError
                  ? 'Enter the 9 to 18 digit account number'
                  : null,
            ),
          ),
          const SizedBox(height: DashuriTokens.space3),
          TextField(
            key: const ValueKey('confirm-account'),
            controller: _confirm,
            enabled: !saving,
            keyboardType: TextInputType.number,
            autocorrect: false,
            enableSuggestions: false,
            decoration: InputDecoration(
              labelText: 'Account number again',
              errorText: state.confirmError
                  ? "The two account numbers don't match"
                  : null,
            ),
          ),
          const SizedBox(height: DashuriTokens.space3),
          TextField(
            key: const ValueKey('ifsc'),
            controller: _ifsc,
            enabled: !saving,
            textCapitalization: TextCapitalization.characters,
            autocorrect: false,
            enableSuggestions: false,
            decoration: InputDecoration(
              labelText: 'IFSC',
              hintText: 'SBIN0001234',
              errorText: state.ifscError ? 'Enter the 11 character IFSC' : null,
            ),
          ),
        ] else
          TextField(
            key: const ValueKey('vpa'),
            controller: _vpa,
            enabled: !saving,
            keyboardType: TextInputType.emailAddress,
            autocorrect: false,
            decoration: InputDecoration(
              labelText: 'UPI ID',
              hintText: 'name@oksbi',
              errorText: state.vpaError
                  ? 'Enter a UPI ID like name@oksbi'
                  : null,
            ),
          ),
        const SizedBox(height: DashuriTokens.space4),
        _ownNameNotice,
        const SizedBox(height: DashuriTokens.space4),
        PrimaryButton(
          label: _bank ? 'Save bank account' : 'Save UPI ID',
          busy: saving,
          onPressed: saving
              ? null
              : () => _bank
                    ? cubit.saveBank(
                        holderName: _name.text,
                        accountNumber: _account.text,
                        confirmAccountNumber: _confirm.text,
                        ifsc: _ifsc.text,
                      )
                    : cubit.save(holderName: _name.text, vpa: _vpa.text),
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
