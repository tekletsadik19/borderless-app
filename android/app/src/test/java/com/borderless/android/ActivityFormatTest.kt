package com.borderless.android

import com.borderless.android.activity.ActivityFormat
import com.borderless.android.home.PreviewHomeRepository
import java.time.LocalDateTime
import java.util.Locale
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Test

class ActivityFormatTest {
    private val now = LocalDateTime.of(2026, 12, 19, 10, 0)
    private val en = Locale.ENGLISH

    @Test fun `days read as today, yesterday, then a short date`() {
        assertEquals("Today", ActivityFormat.day(now.minusHours(3), now, en, "Today", "Yesterday"))
        assertEquals("Yesterday", ActivityFormat.day(now.minusDays(1), now, en, "Today", "Yesterday"))
        assertEquals("12 Dec", ActivityFormat.day(now.minusDays(7), now, en, "Today", "Yesterday"))
        assertEquals("3 Nov 2025", ActivityFormat.day(LocalDateTime.of(2025, 11, 3, 8, 0), now, en, "Today", "Yesterday"))
    }

    @Test fun `months are grouped newest first with this month named`() = runTest {
        val items = PreviewHomeRepository(now).load().transfers
        val groups = ActivityFormat.grouped(items, now, en, "This month")
        assertEquals(listOf("This month", "November", "October"), groups.map { it.first })
        assertEquals(4, groups.first().second.size)
    }

    @Test fun `the summary leaves out what did not complete`() = runTest {
        val (sent, received) = ActivityFormat.summary(PreviewHomeRepository(now).load().transfers, now)
        assertEquals(250_00L + 100_00L + 60_00L, sent.minorUnits)
        assertEquals(40_612_50L + 16_252_50L + 9_751_50L, received.minorUnits)
    }
}
