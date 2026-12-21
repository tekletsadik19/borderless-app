package com.borderless.android.profile

import android.content.Context

/** What the person typed on "Tell us about you". Kept on the device: there is no profile service to hold it. */
data class StoredDetails(val firstName: String, val lastName: String, val birthYear: Int, val birthMonth: Int, val birthDay: Int, val countryCode: String)

class ProfileStore(context: Context) {
    private val sp = context.applicationContext.getSharedPreferences("borderless.profile", Context.MODE_PRIVATE)

    var details: StoredDetails?
        get() = sp.getString("first", null)?.let {
            StoredDetails(it, sp.getString("last", "") ?: "", sp.getInt("y", 0), sp.getInt("m", 0), sp.getInt("d", 0), sp.getString("cc", "") ?: "")
        }
        set(v) {
            sp.edit().apply {
                if (v == null) clear() else putString("first", v.firstName).putString("last", v.lastName)
                    .putInt("y", v.birthYear).putInt("m", v.birthMonth).putInt("d", v.birthDay).putString("cc", v.countryCode)
            }.apply()
        }

    /** The number shown in Settings, kept because a resumed session no longer has it typed in. */
    var phone: String?
        get() = sp.getString("phone", null)
        set(v) { sp.edit().putString("phone", v).apply() }

    fun rename(first: String, last: String) { details?.let { details = it.copy(firstName = first, lastName = last) } }
}
