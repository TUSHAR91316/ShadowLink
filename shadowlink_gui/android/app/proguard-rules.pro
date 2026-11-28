# R8 / ProGuard configuration for ShadowLink dVPN

# Keep Flutter embedding & plugins
-keep class io.flutter.app.** { *; }
-keep class io.flutter.plugin.** { *; }
-keep class io.flutter.util.** { *; }
-keep class io.flutter.view.** { *; }
-keep class io.flutter.** { *; }
-keep class io.flutter.plugins.** { *; }
-dontwarn io.flutter.embedding.**

# Keep gomobile JNI bridge & Go-generated bindings
-keep class go.** { *; }
-keep class mobile.** { *; }
-dontwarn go.**
-dontwarn mobile.**

# Keep Android entry points & VPN service
-keep class com.shadowlink.shadowlink_gui.MainActivity { *; }
-keep class com.shadowlink.shadowlink_gui.ShadowLinkVpnService { *; }
-keepclassmembers class * extends android.net.VpnService { *; }

# Keep native methods
-keepclasseswithmembernames,includedescriptorclasses class * {
    native <methods>;
}

# R8 obfuscation & optimization
-allowaccessmodification
-repackageclasses 'o'
