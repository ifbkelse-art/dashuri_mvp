# Flutter and plugin rules are supplied by their AARs. Extra keeps for SDKs
# that use reflection.
# Razorpay Checkout (com.razorpay:checkout), per Razorpay's Android docs.
-keepattributes *Annotation*
-dontwarn com.razorpay.**
-keep class com.razorpay.** { *; }
-optimizations !method/inlining/
-keepclasseswithmembers class * {
    public void onPayment*(...);
}
-keep class io.getstream.** { *; }
-keep class org.webrtc.** { *; }
-dontwarn org.webrtc.**
# Firebase phone sign-in uses Play Integrity through its own SDK.
-keep class com.google.android.play.core.integrity.** { *; }
-dontwarn com.google.android.play.core.**
