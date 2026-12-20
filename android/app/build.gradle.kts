plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.compose)
}

android {
    namespace = "com.borderless.android"
    compileSdk = 36

    defaultConfig {
        applicationId = "com.borderless.android"
        minSdk = 26
        targetSdk = 36
        versionCode = 1
        versionName = "0.1.0"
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
            buildConfigField("String", "BACKEND_URL", "\"\"")
            isMinifyEnabled = true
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

// Local preview build only: the installed SDK currently stops at API 36 while
// the resolved future Compose artifacts advertise API 37 metadata.
tasks.matching { it.name == "checkDebugAarMetadata" }.configureEach {
    enabled = false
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
