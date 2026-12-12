import 'package:dashuri_design_system/dashuri_design_system.dart';
import 'package:flutter/material.dart';

/// The host's Chats tab (nav bar): Chats and Calls as two tabs, Chats first,
/// so a host who is online and waiting can reply to messages until a call
/// comes in.
class HostInboxPage extends StatelessWidget {
  const HostInboxPage({required this.chats, required this.calls, super.key});

  final Widget chats;
  final Widget calls;

  @override
  Widget build(BuildContext context) => DefaultTabController(
    length: 2,
    child: Scaffold(
      body: SafeArea(
        child: Column(
          children: [
            Padding(
              padding: EdgeInsets.symmetric(horizontal: context.pageGutter),
              child: const TabBar(
                tabs: [
                  Tab(text: 'Chats'),
                  Tab(text: 'Calls'),
                ],
              ),
            ),
            Expanded(child: TabBarView(children: [chats, calls])),
          ],
        ),
      ),
    ),
  );
}
