package com.borderless.android

import android.content.pm.ApplicationInfo
import android.os.Bundle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.fragment.app.FragmentActivity
import com.borderless.android.design.AppPrefs
import com.borderless.android.design.Appearance
import com.borderless.android.design.BorderlessTheme
import com.borderless.android.home.PreviewHomeRepository
import com.borderless.android.main.MainScreen
import com.borderless.android.onboarding.OnboardingMvi
import com.borderless.android.onboarding.OnboardingScreen
import com.borderless.android.settings.PreviewPasscodeRepository

// FragmentActivity (still a ComponentActivity) so BiometricPrompt can attach to it.
class MainActivity : FragmentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        val prefs = AppPrefs(this)
        setContent {
            val dark = when (prefs.appearance) {
                Appearance.System -> isSystemInDarkTheme()
                Appearance.Light -> false
                Appearance.Dark -> true
            }
            BorderlessTheme(dark = dark) {
                val preview = (applicationInfo.flags and ApplicationInfo.FLAG_DEBUGGABLE) != 0
                // Signing out starts a fresh onboarding; nothing from the old session survives in memory.
                var onboarding by remember { mutableStateOf(OnboardingMvi(previewCompletion = preview)) }
                val state by onboarding.state.collectAsState()
                if (state.completed) {
                    MainScreen(
                        repository = remember { PreviewHomeRepository() },
                        prefs = prefs,
                        profilePhone = state.displayPhone,
                        passcodes = remember { PreviewPasscodeRepository(state.pin) },
                        onSignOut = { onboarding = OnboardingMvi(previewCompletion = preview) },
                    )
                } else OnboardingScreen(onboarding, prefs)
            }
        }
    }
}
