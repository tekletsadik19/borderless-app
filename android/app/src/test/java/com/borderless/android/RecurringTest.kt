package com.borderless.android

import com.borderless.android.home.Money
import com.borderless.android.recurring.*
import java.time.LocalDateTime
import kotlinx.coroutines.test.runTest
import org.junit.Assert.*
import org.junit.Test

class RecurringTest {
    // Saturday 2026-12-19 10:00
    private val now = LocalDateTime.of(2026, 12, 19, 10, 0)

    @Test fun `monthly runs on that day at nine, rolling to next month once it has passed`() {
        assertEquals(LocalDateTime.of(2026, 12, 25, 9, 0), RecurringFrequency.Monthly(25).nextRun(now))
        assertEquals(LocalDateTime.of(2027, 1, 1, 9, 0), RecurringFrequency.Monthly(1).nextRun(now))
        assertEquals(LocalDateTime.of(2027, 1, 19, 9, 0), RecurringFrequency.Monthly(19).nextRun(now)) // 09:00 today already passed
    }

    @Test fun `weekly uses 1 as Sunday and never returns a moment in the past`() {
        assertEquals(LocalDateTime.of(2026, 12, 20, 9, 0), RecurringFrequency.Weekly(1).nextRun(now)) // Sunday
        assertEquals(LocalDateTime.of(2026, 12, 21, 9, 0), RecurringFrequency.Weekly(2).nextRun(now)) // Monday
        assertEquals(LocalDateTime.of(2026, 12, 26, 9, 0), RecurringFrequency.Weekly(7).nextRun(now)) // Saturday, today's 09:00 has gone
        assertEquals(LocalDateTime.of(2026, 12, 19, 9, 0).plusDays(7), RecurringFrequency.Weekly(7).nextRun(now))
    }

    @Test fun `creating with the same key twice gives one schedule`() = runTest {
        val repo = PreviewRecurringRepository(now = { now })
        val a = repo.create("r1", "Abebe", Money.eur(5_000), RecurringFrequency.Monthly(1), "k")
        val b = repo.create("r1", "Abebe", Money.eur(5_000), RecurringFrequency.Monthly(1), "k")
        assertEquals(a.id, b.id)
        assertEquals(1, repo.schedules().size)
        assertEquals("ETB", a.estimate.currency)
        assertEquals(825_000L, a.estimate.minorUnits)
    }

    @Test fun `pause, resume, skip and stop change the schedule`() = runTest {
        val repo = PreviewRecurringRepository(now = { now })
        val s = repo.create("r1", "Abebe", Money.eur(5_000), RecurringFrequency.Monthly(25), "k")
        val skipped = repo.skipNext(s.id)
        assertEquals(LocalDateTime.of(2027, 1, 25, 9, 0), skipped.nextRun)
        assertEquals(ScheduleStatus.Paused, repo.setPaused(s.id, true).status)
        assertEquals(ScheduleStatus.Active, repo.setPaused(s.id, false).status)
        repo.cancel(s.id)
        assertTrue(repo.schedules().isEmpty())
        assertThrows(RecurringException::class.java) { kotlinx.coroutines.runBlocking { repo.skipNext(s.id) } }
    }
}
