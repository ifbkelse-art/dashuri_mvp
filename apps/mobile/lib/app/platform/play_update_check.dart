import 'dart:async';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:in_app_update/in_app_update.dart';

import '../observers/debug_logger.dart';

/// On start, asks Google Play whether a newer Dashuri version is out and,
/// if so, shows Play's own update screen (full-screen when Play allows it,
/// otherwise a background download that installs on restart). Lets a bad
/// version be replaced. Only Android installs from Play can do this:
/// anywhere else (sideloaded APK, emulator without Play, iOS) the check
/// fails and the app carries on as normal.
Future<void> checkForPlayUpdate(DebugLogger logger) async {
  if (kIsWeb || !Platform.isAndroid) return;
  try {
    final info = await InAppUpdate.checkForUpdate();
    switch (info.updateAvailability) {
      case UpdateAvailability.updateAvailable ||
          UpdateAvailability.developerTriggeredUpdateInProgress:
        if (info.immediateUpdateAllowed) {
          await InAppUpdate.performImmediateUpdate();
        } else if (info.flexibleUpdateAllowed) {
          final started = await InAppUpdate.startFlexibleUpdate();
          if (started == AppUpdateResult.success) {
            await InAppUpdate.completeFlexibleUpdate();
          }
        }
      case _:
        return;
    }
  } on Object catch (e) {
    logger.info('Play update check skipped', context: {'reason': '$e'});
  }
}
