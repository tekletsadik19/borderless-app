package com.borderless.android.design

import android.content.Context
import com.borderless.android.R
import androidx.annotation.StringRes
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue

enum class Appearance(@StringRes val title: Int) { System(R.string.system), Light(R.string.light), Dark(R.string.dark) }

/** Languages the app offers, each in its own script (iOS `AppLanguage`). */
enum class AppLanguage(val code: String, val nativeName: String) {
    English("en", "English"), Amharic("am", "አማርኛ"), Oromo("om", "Afaan Oromoo"), Tigrinya("ti", "ትግርኛ"),
}

/** Device-local preferences, observable by Compose. The iOS `@AppStorage` equivalents. */
class AppPrefs(context: Context) {
    private val sp = context.applicationContext.getSharedPreferences("borderless.prefs", Context.MODE_PRIVATE)

    var hideBalances by mutableStateOf(sp.getBoolean("hideBalances", false))
        private set
    var appearance by mutableStateOf(runCatching { Appearance.valueOf(sp.getString("pref.appearance", null) ?: "System") }.getOrDefault(Appearance.System))
        private set
    var language by mutableStateOf(AppLanguage.entries.firstOrNull { it.code == sp.getString("pref.language", null) } ?: AppLanguage.English)
        private set
    var biometrics by mutableStateOf(sp.getBoolean("pref.biometrics", false))
        private set
    var frozen by mutableStateOf(sp.getBoolean("pref.frozen", false))
        private set
    var transferUpdates by mutableStateOf(sp.getBoolean("pref.transferUpdates", true))
        private set
    var rateAlerts by mutableStateOf(sp.getBoolean("pref.rateAlerts", true))
        private set
    var premium by mutableStateOf(sp.getBoolean("pref.premium", false))
        private set
    var offers by mutableStateOf(sp.getBoolean("pref.offers", false))
        private set
    var savingsPromoDismissed by mutableStateOf(sp.getBoolean("savings.promo.dismissed", false))
        private set

    /** When the rate-widget suggestion last appeared, or null if never. */
    var widgetPromptShownAt by mutableStateOf(sp.getLong("widget.prompt.shown", -1L).takeIf { it >= 0 })
        private set
    fun markWidgetPromptShown(now: Long = System.currentTimeMillis()) { widgetPromptShownAt = now; sp.edit().putLong("widget.prompt.shown", now).apply() }

    fun changeHideBalances(v: Boolean) { hideBalances = v; sp.edit().putBoolean("hideBalances", v).apply() }
    fun changeAppearance(v: Appearance) { appearance = v; sp.edit().putString("pref.appearance", v.name).apply() }
    fun changeLanguage(v: AppLanguage) { language = v; sp.edit().putString("pref.language", v.code).apply() }
    fun changeBiometrics(v: Boolean) { biometrics = v; sp.edit().putBoolean("pref.biometrics", v).apply() }
    fun changeFrozen(v: Boolean) { frozen = v; sp.edit().putBoolean("pref.frozen", v).apply() }
    fun changeTransferUpdates(v: Boolean) { transferUpdates = v; sp.edit().putBoolean("pref.transferUpdates", v).apply() }
    fun changeRateAlerts(v: Boolean) { rateAlerts = v; sp.edit().putBoolean("pref.rateAlerts", v).apply() }
    fun changePremium(v: Boolean) { premium = v; sp.edit().putBoolean("pref.premium", v).apply() }
    fun dismissSavingsPromo() { savingsPromoDismissed = true; sp.edit().putBoolean("savings.promo.dismissed", true).apply() }
    fun changeOffers(v: Boolean) { offers = v; sp.edit().putBoolean("pref.offers", v).apply() }
}
