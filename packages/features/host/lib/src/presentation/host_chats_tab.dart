import 'package:flutter/widgets.dart';

/// The chat inbox for the host's Chats tab. The host feature does not depend
/// on the chat feature, so the app registers this in GetIt. With it, the
/// host Chats tab shows Chats and Calls as two tabs; without it, Calls only.
final class HostChatsTab {
  const HostChatsTab(this.build);

  final WidgetBuilder build;
}
