# Security-sensitive rules will be added with Keystore, Connect, and Play
# Integrity implementations. Do not disable R8 as a substitute for backend
# authorization.

# protobuf-lite reads generated message fields by name at runtime.
-keepclassmembers class * extends com.google.protobuf.GeneratedMessageLite {
    <fields>;
}
-keep class com.borderless.**.v1.** { *; }
# Connect-Kotlin builds service clients and codecs reflectively.
-keep class com.connectrpc.** { *; }
-dontwarn com.google.errorprone.annotations.**
