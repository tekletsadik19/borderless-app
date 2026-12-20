package com.borderless.android

import com.borderless.android.widget.WidgetPromptPolicy
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class WidgetPromptPolicyTest {
    private val day = 24L * 60 * 60 * 1000

    @Test fun `asks once when the widget is missing and never when it is installed`() {
        assertTrue(WidgetPromptPolicy.shouldPrompt(installed = false, lastShownMs = null, nowMs = 1_000))
        assertFalse(WidgetPromptPolicy.shouldPrompt(installed = true, lastShownMs = null, nowMs = 1_000))
    }

    @Test fun `leaves people alone for thirty days after asking`() {
        assertFalse(WidgetPromptPolicy.shouldPrompt(false, lastShownMs = 0, nowMs = 29 * day))
        assertTrue(WidgetPromptPolicy.shouldPrompt(false, lastShownMs = 0, nowMs = 30 * day))
    }
}
