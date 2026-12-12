package com.bkenterprises.dashuri_mobile

import android.os.Bundle
import android.view.WindowManager
import androidx.core.view.WindowCompat
import io.flutter.embedding.android.FlutterFragmentActivity
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodChannel

/**
 * FlutterFragmentActivity: required by payment and video SDKs that show
 * fragments.
 */
class MainActivity : FlutterFragmentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        // Edge-to-edge on every Android version, as Android 15+ does by
        // default for apps targeting SDK 35+. Flutter lays out under the
        // system bars using their insets.
        //
        // Not androidx.activity.enableEdgeToEdge(): on older Android versions
        // it calls the deprecated Window.setStatusBarColor and
        // setNavigationBarColor, which Play Console flagged on release 35
        // (EdgeToEdgeApi23/26/29/35). This call sets no bar colours.
        WindowCompat.setDecorFitsSystemWindows(window, false)
        super.onCreate(savedInstanceState)
    }

    override fun configureFlutterEngine(flutterEngine: FlutterEngine) {
        super.configureFlutterEngine(flutterEngine)
        // SecureScreen (design system): blocks screenshots and screen
        // recording on the video call and on photos of other people.
        // KeepScreenOn: keeps the screen on during a call.
        MethodChannel(flutterEngine.dartExecutor.binaryMessenger, "dashuri/secure_screen")
            .setMethodCallHandler { call, result ->
                val flag = when (call.method) {
                    "setSecure" -> WindowManager.LayoutParams.FLAG_SECURE
                    // KeepScreenOn: the call screen must not time out.
                    "setKeepScreenOn" -> WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON
                    else -> null
                }
                if (flag == null) {
                    result.notImplemented()
                } else {
                    if (call.arguments == true) window.addFlags(flag) else window.clearFlags(flag)
                    result.success(null)
                }
            }
    }
}
