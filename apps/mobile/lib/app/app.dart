import 'dart:async';

import 'package:dashuri_core/dashuri_core.dart';
import 'package:dashuri_design_system/dashuri_design_system.dart';
import 'package:dashuri_navigation/dashuri_navigation.dart';
import 'package:feature_auth/feature_auth.dart';
import 'package:feature_chat/feature_chat.dart';
import 'package:feature_host/feature_host.dart';
import 'package:feature_notifications/feature_notifications.dart';
import 'package:feature_purchases/feature_purchases.dart';
import 'package:feature_video_call/feature_video_call.dart';
import 'package:flutter/material.dart';
import 'package:flutter_bloc/flutter_bloc.dart';

import 'calls/active_call_resume_binding.dart';
import 'di/injector.dart';
import 'experience/app_experience_controller.dart';
import 'platform/push_notifications.dart';
import 'purchases/purchase_recovery_binding.dart';
import 'router/app_router.dart';

/// Root widget: app-wide BLoCs, theme and router. No pages here.
class DashuriApp extends StatefulWidget {
  const DashuriApp({super.key});

  @override
  State<DashuriApp> createState() => _DashuriAppState();
}

class _DashuriAppState extends State<DashuriApp> {
  late final SessionCubit _session = sl<SessionCubit>();
  late final AppExperienceController _experience =
      sl<AppExperienceController>();
  late final GoRouter _router = buildRouter(
    session: _session,
    experience: _experience,
    backendConfigured: backendConfigured,
    reelsEnabled: reelsEnabled,
    // The unread count on the Chats tab (one counter per signed-in shell).
    unreadChats: sl.isRegistered<UnreadChatsCubit>()
        ? () => sl<UnreadChatsCubit>()
        : null,
  );

  /// Re-reads the account when the app returns to the foreground, so changes
  /// made elsewhere (e.g. host approval) apply without a restart. Quiet: a
  /// failure keeps the current account.
  late final AppLifecycleListener _lifecycle = AppLifecycleListener(
    onResume: () {
      unawaited(_session.refreshAccountQuietly());
      _purchaseRecovery?.onResume();
      _activeCall?.onResume();
    },
  );

  /// Finishes Play purchases paid but never verified (e.g. the app was
  /// killed mid-purchase), at sign-in and on every resume.
  late final PurchaseRecoveryBinding? _purchaseRecovery =
      sl.isRegistered<PurchaseRecovery>()
      ? PurchaseRecoveryBinding(sl<PurchaseRecovery>().run)
      : null;

  /// Returns to a call still live on the server after the app was killed or
  /// backgrounded (at sign-in and on every resume). One live call per user,
  /// so the newest call is the only candidate.
  late final ActiveCallResumeBinding? _activeCall =
      sl.isRegistered<GetCallHistory>()
      ? ActiveCallResumeBinding(
          findLiveCall: () async {
            final result = await sl<GetCallHistory>()(
              const PageRequest(limit: 1),
            );
            if (result case Success(:final value) when value.items.isNotEmpty) {
              final newest = value.items.first;
              const live = {
                CallPhase.accepted,
                CallPhase.connecting,
                CallPhase.active,
                CallPhase.paused,
              };
              if (live.contains(newest.phase)) return newest.callId;
            }
            return null;
          },
          open: (callId) => unawaited(
            _router.push(
              RoutePaths.withParams(RoutePaths.call, {'callId': callId}),
            ),
          ),
          isCallScreenOpen: () =>
              sl.isRegistered<CallScreenRegistry>() &&
              sl<CallScreenRegistry>().anyOpen,
        )
      : null;

  /// Message notifications: token registration at sign-in, and a tapped
  /// notification opens its chat. Null when the build has no Firebase.
  late final PushNotificationsBinding? _push = sl.isRegistered<PushPlatform>()
      ? PushNotificationsBinding(
          platform: sl<PushPlatform>(),
          register: sl<RegisterDevice>(),
          open: (location) => unawaited(_router.push(location)),
          logger: sl<AppLogger>(),
        )
      : null;

  @override
  void initState() {
    super.initState();
    _experience.bind(_session);
    _purchaseRecovery?.bind(_session.stream, _session.state);
    _push?.bind(_session.stream, _session.state);
    _activeCall?.bind(_session.stream, _session.state);
    _session.start();
    _lifecycle; // start listening
  }

  @override
  void dispose() {
    unawaited(_purchaseRecovery?.dispose());
    unawaited(_push?.dispose());
    unawaited(_activeCall?.dispose());
    _lifecycle.dispose();
    _router.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => BlocProvider.value(
    value: _session,
    child: MaterialApp.router(
      title: 'Dashuri',
      theme: DashuriTheme.light(),
      darkTheme: DashuriTheme.dark(),
      routerConfig: _router,
      // V16: a ringing call for this user opens the incoming-call screen
      // from anywhere in the app.
      builder: (context, child) => IncomingCallWatcher(
        onIncomingCall: (callId) {
          // Host Home learns about the ring BEFORE the call screen opens:
          // an incoming call always comes first.
          if (sl.isRegistered<HostPresenceController>()) {
            sl<HostPresenceController>().notifyIncomingCall(callId);
          }
          unawaited(
            _router.push(
              '${RoutePaths.withParams(RoutePaths.call, {'callId': callId})}?incoming=1',
            ),
          );
        },
        child: AppCapabilities(
          inAppPurchases: inAppPurchasesEnabled,
          child: child ?? const SizedBox.shrink(),
        ),
      ),
    ),
  );
}
