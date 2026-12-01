import 'package:flutter/widgets.dart';

import '../application/call_screen_registry.dart';

/// Marks a call screen as open in [registry] for as long as it is mounted.
class CallScreenPresence extends StatefulWidget {
  const CallScreenPresence({
    required this.callId,
    required this.registry,
    required this.child,
    super.key,
  });

  final String callId;
  final CallScreenRegistry registry;
  final Widget child;

  @override
  State<CallScreenPresence> createState() => _CallScreenPresenceState();
}

class _CallScreenPresenceState extends State<CallScreenPresence> {
  @override
  void initState() {
    super.initState();
    widget.registry.opened(widget.callId);
  }

  @override
  void dispose() {
    widget.registry.closed(widget.callId);
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => widget.child;
}
