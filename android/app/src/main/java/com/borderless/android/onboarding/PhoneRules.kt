package com.borderless.android.onboarding

import android.content.Context
import io.michaelrocks.libphonenumber.android.PhoneNumberUtil as AndroidPhoneNumberUtil

/** What counts as a real phone number for the chosen country. */
interface PhoneRules {
    /** The number in international form (`+31612345678`) if [digits] are a real number in [country], else null. */
    fun e164(country: Country, digits: String): String?

    /** True once enough digits are typed that calling the number wrong is fair, not nagging mid-typing. */
    fun longEnoughToJudge(country: Country, digits: String): Boolean
}

/** The old iOS rule (6 to 12 digits), kept for unit tests and as the fallback. */
object LengthOnlyPhoneRules : PhoneRules {
    override fun e164(country: Country, digits: String) =
        if (digits.length in 6..12) "+${country.dialCode}${digits.trimStart('0')}" else null

    override fun longEnoughToJudge(country: Country, digits: String) = digits.length >= 12
}

/** Google's libphonenumber: each country's real numbering plan (length, prefixes, mobile or fixed line). */
class LibPhoneRules(context: Context) : PhoneRules {
    private val util = AndroidPhoneNumberUtil.createInstance(context.applicationContext)

    override fun e164(country: Country, digits: String): String? {
        if (digits.isEmpty()) return null
        return try {
            val number = util.parse(digits, country.regionCode)
            if (util.isValidNumberForRegion(number, country.regionCode)) util.format(number, AndroidPhoneNumberUtil.PhoneNumberFormat.E164) else null
        } catch (_: io.michaelrocks.libphonenumber.android.NumberParseException) {
            null
        }
    }

    override fun longEnoughToJudge(country: Country, digits: String): Boolean {
        val example = util.getExampleNumber(country.regionCode) ?: return digits.length >= 12
        return digits.trimStart('0').length >= example.nationalNumber.toString().length
    }
}
