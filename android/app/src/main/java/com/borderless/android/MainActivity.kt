package com.borderless.android

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.SystemBarStyle
import androidx.activity.enableEdgeToEdge
import android.content.pm.ApplicationInfo
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import com.borderless.android.design.BorderlessTheme
import com.borderless.android.home.PreviewHomeRepository
import com.borderless.android.main.MainScreen
import androidx.compose.runtime.remember
import com.borderless.android.onboarding.OnboardingMvi
import com.borderless.android.onboarding.OnboardingScreen

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        setContent {
            BorderlessTheme {
                val preview = (applicationInfo.flags and ApplicationInfo.FLAG_DEBUGGABLE) != 0
                val onboarding = remember { OnboardingMvi(previewCompletion = preview) }
                val state by onboarding.state.collectAsState()
                if (state.completed) MainScreen(remember { PreviewHomeRepository() }) else OnboardingScreen(onboarding)
            }
        }
    }
}
