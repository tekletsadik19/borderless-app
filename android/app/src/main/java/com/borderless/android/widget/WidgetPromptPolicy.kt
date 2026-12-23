package com.borderless.android.widget

/** When to suggest the rate widget: once it is missing, then not again for a month (iOS `WidgetPromptPolicy`). */
object WidgetPromptPolicy {
    const val COOLDOWN_MS = 30L * 24 * 60 * 60 * 1000

    fun shouldPrompt(installed: Boolean, lastShownMs: Long?, nowMs: Long): Boolean {
        if (installed) return false
        return lastShownMs == null || nowMs - lastShownMs >= COOLDOWN_MS
    }
}
