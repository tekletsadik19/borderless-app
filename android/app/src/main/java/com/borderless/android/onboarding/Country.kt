package com.borderless.android.onboarding

import java.util.Locale

/** A calling-code choice for the phone step: the European countries the diaspora sends from, plus Ethiopia. Mirrors iOS `Country`. */
data class Country(val regionCode: String, val dialCode: String) {
    val name: String get() = Locale("", regionCode).getDisplayCountry(Locale.getDefault())


    companion object {
        val all = listOf(
            "NL" to "31", "DE" to "49", "FR" to "33", "BE" to "32", "IT" to "39", "ES" to "34",
            "SE" to "46", "NO" to "47", "DK" to "45", "FI" to "358", "GB" to "44", "IE" to "353",
            "CH" to "41", "AT" to "43", "ET" to "251",
        ).map { Country(it.first, it.second) }

        /** The device region if supported; Ethiopia stays selectable but is never the default. */
        val deviceDefault: Country get() = all.firstOrNull { it.regionCode == Locale.getDefault().country && it.regionCode != "ET" } ?: all[0]
    }
}
