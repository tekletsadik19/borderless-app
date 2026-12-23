package com.borderless.android

import com.borderless.android.home.Money
import com.borderless.android.recurring.RecurringPrefill
import org.junit.Assert.assertEquals
import org.junit.Test

class RecurringPrefillTest {
    @Test fun `repeating a transfer keeps the person and the whole euros`() {
        val p = RecurringPrefill.from("Abebe Kebede", Money.eur(100_00))
        assertEquals("Abebe Kebede", p.recipientName); assertEquals(100L, p.euros)
        assertEquals(12L, RecurringPrefill.from("X", Money.eur(12_99)).euros)
    }
}
