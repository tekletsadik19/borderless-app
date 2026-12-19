package com.borderless.android

import com.borderless.android.rates.*
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import org.junit.Assert.*
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class RateAlertsTest {
    private fun kotlinx.coroutines.test.TestScope.model(fail: () -> Boolean = { false }) =
        RateAlertsModel(PreviewRateAlertsRepository(0, fail), TestScope(StandardTestDispatcher(testScheduler)))

    @Test fun `an alert is reached once the current rate meets the target`() {
        assertTrue(RateAlert("a", "EUR", "ETB", 160.0, 165.0, true).triggered)
        assertFalse(RateAlert("a", "EUR", "ETB", 170.0, 165.0, true).triggered)
        assertEquals("EUR → ETB", RateAlert("a", "EUR", "ETB", 170.0, 165.0, true).pairLabel)
    }

    @Test fun `loading brings the alerts and a thirty day history`() = runTest {
        val m = model(); m.load(); advanceUntilIdle()
        assertEquals(RatesPhase.Loaded, m.state.value.phase)
        assertEquals(2, m.state.value.alerts.size)
        assertEquals(30, m.state.value.history!!.points.size)
    }

    @Test fun `a failed load shows the failed phase`() = runTest {
        val m = model { true }; m.load(); advanceUntilIdle()
        assertEquals(RatesPhase.Failed, m.state.value.phase)
    }

    @Test fun `target text accepts a comma and a new alert goes to the top`() = runTest {
        val m = model(); m.load(); advanceUntilIdle()
        m.startCreate(); assertFalse(m.state.value.canSave)
        m.setTarget("171,5"); assertEquals(171.5, m.state.value.parsedTarget!!, 0.0001)
        m.save(); advanceUntilIdle()
        assertEquals(171.5, m.state.value.alerts.first().targetRate, 0.0001)
        assertFalse(m.state.value.creating)
    }

    @Test fun `editing keeps one alert and deleting removes it`() = runTest {
        val m = model(); m.load(); advanceUntilIdle()
        val first = m.state.value.alerts.first()
        m.startEdit(first); assertEquals("170.0", m.state.value.targetText)
        m.setTarget("172"); m.save(); advanceUntilIdle()
        assertEquals(2, m.state.value.alerts.size); assertEquals(172.0, m.state.value.alerts.first { it.id == first.id }.targetRate, 0.0001)
        m.delete(first); advanceUntilIdle()
        assertEquals(1, m.state.value.alerts.size)
    }
}
