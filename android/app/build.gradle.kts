plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.compose)
}

android {
    namespace = "com.borderless.android"
    compileSdk = 37

    defaultConfig {
        applicationId = "com.borderless.android"
        minSdk = 26
        targetSdk = 36
        versionCode = 1
        versionName = "0.1.0"
    }

    // Release signing comes from the environment so no key material is committed. Without it the release APK is unsigned.
    //   BORDERLESS_KEYSTORE (path), BORDERLESS_KEYSTORE_PASSWORD, BORDERLESS_KEY_ALIAS, BORDERLESS_KEY_PASSWORD
    val releaseKeystore = System.getenv("BORDERLESS_KEYSTORE")
    signingConfigs {
        if (releaseKeystore != null) {
            create("release") {
                storeFile = file(releaseKeystore)
                storePassword = System.getenv("BORDERLESS_KEYSTORE_PASSWORD")
                keyAlias = System.getenv("BORDERLESS_KEY_ALIAS")
                keyPassword = System.getenv("BORDERLESS_KEY_PASSWORD")
            }
        }
    }

    buildTypes {
        debug {
            applicationIdSuffix = ".debug"
            versionNameSuffix = "-debug"
            // The HTTPS base URL of a development backend (a tunnel to `docker compose`, see docs/partner-demo.md). Empty keeps
            // the preview fixtures. Set with -PborderlessBackendUrl=https://... or BORDERLESS_BACKEND_URL.
            val backend = (project.findProperty("borderlessBackendUrl") as String?) ?: System.getenv("BORDERLESS_BACKEND_URL") ?: ""
            buildConfigField("String", "BACKEND_URL", "\"${backend.trimEnd('/')}\"")
        }
        release {
            // The production HTTPS base URL, set at build time (-PborderlessBackendUrl or BORDERLESS_BACKEND_URL). Never a tunnel.
            val backend = (project.findProperty("borderlessBackendUrl") as String?) ?: System.getenv("BORDERLESS_BACKEND_URL") ?: ""
            buildConfigField("String", "BACKEND_URL", "\"${backend.trimEnd('/')}\"")
            if (releaseKeystore != null) signingConfig = signingConfigs.getByName("release")
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(
                getDefaultProguardFile("proguard-android-optimize.txt"),
                "proguard-rules.pro",
            )
        }
    }

    buildFeatures { compose = true; buildConfig = true }
    sourceSets.named("main") {
        java.directories.add("../../proto/gen/kotlin")
        kotlin.directories.add("../../proto/gen/kotlin")
    }
    packaging { resources.excludes += "/META-INF/{AL2.0,LGPL2.1}" }
}

dependencies {
    implementation(libs.androidx.core.ktx)
    implementation(libs.androidx.activity.compose)
    implementation(libs.androidx.biometric)
    // BiometricPrompt drags in fragment 1.2.5, which rejects the request codes activity 1.12 uses for permission launchers (crash on Allow).
    implementation(libs.androidx.fragment)
    implementation(platform(libs.androidx.compose.bom))
    implementation(libs.androidx.compose.ui)
    implementation(libs.androidx.compose.ui.tooling.preview)
    implementation(libs.androidx.compose.material3)
    implementation(libs.connect.kotlin.okhttp)
    implementation(libs.connect.kotlin.google.javalite.ext)
    implementation(libs.protobuf.javalite)
    implementation(libs.protobuf.kotlin.lite)
    implementation(libs.okhttp)
    implementation(libs.libphonenumber)
    implementation(libs.kotlinx.coroutines.android)
    debugImplementation(libs.androidx.compose.ui.tooling)
    testImplementation(libs.junit)
    testImplementation(libs.kotlinx.coroutines.core)
    testImplementation(libs.kotlinx.coroutines.test)
}
