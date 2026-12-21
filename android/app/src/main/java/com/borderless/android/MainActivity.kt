package com.borderless.android

import android.content.pm.ApplicationInfo
import android.os.Bundle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import android.content.res.Configuration
import java.util.Locale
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
import com.borderless.android.home.ConnectHomeRepository
import com.borderless.android.profile.ConnectKycClient
import com.borderless.android.profile.ProfileStore
import com.borderless.android.send.ConnectSendClient
import com.borderless.android.onboarding.OnboardingStep
import com.borderless.android.identity.AuthRepository
import com.borderless.android.recipients.ConnectRecipientsClient
import com.borderless.android.shortcuts.AppShortcuts
import com.borderless.android.shortcuts.ShortcutTarget
import com.borderless.android.identity.ConnectIdentityClient
import com.borderless.android.identity.SimulatedDeviceAttester
import com.borderless.android.onboarding.LibPhoneRules
import com.borderless.android.onboarding.RealOnboardingBackend
import com.borderless.android.security.EncryptedSessionStore
import androidx.compose.runtime.rememberCoroutineScope
import kotlinx.coroutines.withContext
import kotlinx.coroutines.Dispatchers
import androidx.compose.runtime.LaunchedEffect
import com.borderless.android.main.MainScreen
import com.borderless.android.onboarding.OnboardingMvi
import com.borderless.android.onboarding.OnboardingScreen
import com.borderless.android.settings.PreviewPasscodeRepository

// FragmentActivity (still a ComponentActivity) so BiometricPrompt can attach to it.
class MainActivity : FragmentActivity() {
    /** A launcher shortcut or the rate widget asks for Send, Add money or a recipient; read from the launch intent and from a tap while already running. */
    private var shortcut by mutableStateOf<ShortcutTarget?>(null)

    override fun onNewIntent(intent: android.content.Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        shortcut = AppShortcuts.from(intent)
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        val prefs = AppPrefs(this)
        if (savedInstanceState == null) shortcut = AppShortcuts.from(intent)
        setContent {
            val dark = when (prefs.appearance) {
                Appearance.System -> isSystemInDarkTheme()
                Appearance.Light -> false
                Appearance.Dark -> true
            }
            // Apply the in-app language without recreating the activity (which would drop session state).
            val base = LocalContext.current
            val localized = remember(prefs.language, base) {
                val cfg = Configuration(base.resources.configuration).apply {
                    setLocale(if (prefs.language.code == "en") Locale.ENGLISH else Locale.forLanguageTag(prefs.language.code))
                }
                base.createConfigurationContext(cfg)
            }
            // The localized context is not an Activity, so Compose cannot find the result registry through it:
            // without this, any permission or picker launcher (notifications, camera, photos) crashes.
            CompositionLocalProvider(
                LocalContext provides localized, LocalConfiguration provides localized.resources.configuration,
                androidx.activity.compose.LocalActivityResultRegistryOwner provides this,
            ) {
            BorderlessTheme(dark = dark) {
                val preview = (applicationInfo.flags and ApplicationInfo.FLAG_DEBUGGABLE) != 0
                // Signing out starts a fresh onboarding; nothing from the old session survives in memory.
                // A debug build given a backend URL signs in for real; without one it runs on the preview fixtures.
                val scope = rememberCoroutineScope()
                val auth = remember {
                    if (preview && BuildConfig.BACKEND_URL.startsWith("https://")) AuthRepository(ConnectIdentityClient(BuildConfig.BACKEND_URL), EncryptedSessionStore(this@MainActivity)) else null
                }
                val backend = remember { auth?.let { RealOnboardingBackend(it, SimulatedDeviceAttester()) { prefs.language.ordinal + 1 } } }
                val profileStore = remember { ProfileStore(this@MainActivity) }
                val token: suspend () -> String = { auth!!.validAccessToken() }
                val recipientsClient = remember(auth) { auth?.let { ConnectRecipientsClient(BuildConfig.BACKEND_URL, token = token) } }
                val sendClient = remember(auth) { recipientsClient?.let { ConnectSendClient(BuildConfig.BACKEND_URL, token, it) } }
                val scheduler = remember(auth) { recipientsClient?.let { r -> sendClient?.let { sc -> com.borderless.android.recurring.ConnectSchedulerClient(BuildConfig.BACKEND_URL, token, r, sc::rate) } } }
                val kycClient = remember(auth) { auth?.let { ConnectKycClient(BuildConfig.BACKEND_URL, token) { profileStore.details } } }
                val phoneRules = remember { LibPhoneRules(this@MainActivity) }
                fun newOnboarding() = OnboardingMvi(previewCompletion = preview, backend = backend, scope = scope, phoneRules = phoneRules)
                var onboarding by remember { mutableStateOf(newOnboarding()) }
                // A saved session that the server still accepts skips sign-in. Offline or refused, the person signs in as usual.
                LaunchedEffect(auth) {
                    val session = auth?.let { runCatching { withContext(Dispatchers.IO) { it.refresh() } }.getOrNull() }
                    if (session != null) onboarding.resume(session)
                }
                val state by onboarding.state.collectAsState()
                LaunchedEffect(state.completed, state.displayPhone) {
                    state.displayPhone?.takeIf { state.completed && it.count(Char::isDigit) > 6 }?.let { profileStore.phone = it }
                }
                // The details typed at sign-up are kept on the device: Home greets by name and KYC names the applicant.
                LaunchedEffect(state.step) {
                    val d = state.details
                    if (state.step == OnboardingStep.Verification && d.isComplete(java.time.LocalDate.now())) profileStore.details = d.stored()
                }
                if (state.completed) {
                    val security = remember(auth) { auth?.let { com.borderless.android.settings.ConnectAccountSecurityClient(BuildConfig.BACKEND_URL, token) } }
                    MainScreen(
                        repository = remember(auth) { if (sendClient != null && kycClient != null) ConnectHomeRepository(profileStore, sendClient, kycClient) else PreviewHomeRepository() },
                        prefs = prefs,
                        profilePhone = state.displayPhone?.takeIf { it.count(Char::isDigit) > 6 } ?: profileStore.phone,
                        passcodes = security ?: remember { PreviewPasscodeRepository(state.pin) },
                        devicesRepository = security, live = auth != null,
                        shortcut = shortcut, onShortcutHandled = { shortcut = null },
                        recipients = recipientsClient,
                        walletRepository = remember(auth) { auth?.let { com.borderless.android.wallet.ConnectWalletClient(BuildConfig.BACKEND_URL, token = token) } },
                        sendRepository = sendClient,
                        kycRepository = kycClient,
                        billPayRepository = remember(auth) { auth?.let { com.borderless.android.bills.ConnectBillPayClient(BuildConfig.BACKEND_URL, token) } },
                        recurringRepository = scheduler?.recurring,
                        rateAlertsRepository = scheduler?.rateAlerts,
                        growthRepository = remember(auth) { auth?.let { com.borderless.android.rewards.ConnectGrowthClient(BuildConfig.BACKEND_URL, token) } },
                        savingsRepository = remember(auth) { auth?.let { com.borderless.android.savings.ConnectSavingsClient(BuildConfig.BACKEND_URL, token) } },
                        onSignOut = { AppShortcuts.clear(this@MainActivity); profileStore.details = null; profileStore.phone = null; auth?.logout(); onboarding = newOnboarding() },
                    )
                } else OnboardingScreen(onboarding, prefs, kycClient)
            }
            }
        }
    }
}
