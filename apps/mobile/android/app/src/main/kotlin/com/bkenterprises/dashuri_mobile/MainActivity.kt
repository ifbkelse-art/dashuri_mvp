package com.bkenterprises.dashuri_mobile

import android.os.Bundle
import androidx.core.view.WindowCompat
import io.flutter.embedding.android.FlutterFragmentActivity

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
}
