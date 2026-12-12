package com.bkenterprises.dashuri_mobile

import android.os.Bundle
import androidx.activity.enableEdgeToEdge
import io.flutter.embedding.android.FlutterFragmentActivity

/**
 * FlutterFragmentActivity: required by payment and video SDKs that show
 * fragments.
 */
class MainActivity : FlutterFragmentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        // Edge-to-edge on every Android version, as Android 15+ does by
        // default for apps targeting SDK 35+ (Play Console recommendation).
        // Flutter already lays out under the system bars using their insets.
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
    }
}
