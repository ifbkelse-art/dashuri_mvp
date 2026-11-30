import 'package:dashuri_design_system/dashuri_design_system.dart';
import 'package:flutter/material.dart';

import '../../domain/entities/billing_state.dart';

/// After the user picks the alternative billing system in Google Play's
/// choice screen: Google requires the buyer's Indian state in Dashuri's
/// report of the transaction. Returns one of [IndianBillingStates.values].
class BillingStateSheet extends StatefulWidget {
  const BillingStateSheet({super.key, this.initial});

  final String? initial;

  @override
  State<BillingStateSheet> createState() => _BillingStateSheetState();
}

class _BillingStateSheetState extends State<BillingStateSheet> {
  late String? _selected = widget.initial;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return SafeArea(
      child: ConstrainedBox(
        constraints: BoxConstraints(
          maxHeight: MediaQuery.sizeOf(context).height * .8,
        ),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Padding(
              padding: const EdgeInsets.symmetric(
                horizontal: DashuriTokens.space4,
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text('Your state', style: theme.textTheme.titleLarge),
                  const SizedBox(height: DashuriTokens.space1),
                  Text(
                    'Needed for the GST record of this payment.',
                    style: theme.textTheme.bodyMedium?.copyWith(
                      color: theme.colorScheme.onSurfaceVariant,
                    ),
                  ),
                ],
              ),
            ),
            const SizedBox(height: DashuriTokens.space2),
            Flexible(
              child: RadioGroup<String>(
                groupValue: _selected,
                onChanged: (v) => setState(() => _selected = v),
                child: ListView(
                  shrinkWrap: true,
                  children: [
                    for (final s in IndianBillingStates.values)
                      RadioListTile<String>(
                        value: s,
                        title: Text(IndianBillingStates.label(s)),
                      ),
                  ],
                ),
              ),
            ),
            Padding(
              padding: const EdgeInsets.all(DashuriTokens.space4),
              child: PrimaryButton(
                label: 'Continue to payment',
                onPressed: _selected == null
                    ? null
                    : () => Navigator.pop(context, _selected),
              ),
            ),
          ],
        ),
      ),
    );
  }
}
