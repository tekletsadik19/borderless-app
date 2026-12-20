package com.borderless.android

import com.borderless.android.home.Money
import com.borderless.android.rewards.PreviewGrowthRepository
import com.borderless.android.rewards.RewardsModel
import com.borderless.android.rewards.RewardsPhase
import com.borderless.android.rewards.RewardsPresentation
import com.borderless.android.rewards.RewardsSummary
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class RewardsTest {
    private fun summary(qualified: Int, needed: Int) = RewardsSummary(Money.eur(0), emptyList(), qualified, needed, emptyList())

    @Test fun `progress is a share of the invites needed and never leaves zero to one`() {
        assertEquals(1f / 3, RewardsPresentation.progress(summary(1, 3)), 0.001f)
        assertEquals(1f, RewardsPresentation.progress(summary(5, 3)), 0f)
        assertEquals(0f, RewardsPresentation.progress(summary(1, 0)), 0f)
        assertEquals(2, RewardsPresentation.remaining(summary(1, 3)))
        assertEquals(0, RewardsPresentation.remaining(summary(5, 3)))
    }

    @Test fun `loading brings the code, the invites, the balance and the terms together`() = runTest {
        val scope = TestScope(StandardTestDispatcher(testScheduler))
        val model = RewardsModel(PreviewGrowthRepository(latencyMs = 0), scope)
        model.load(); scope.advanceUntilIdle()
        val s = model.state.value
        assertEquals(RewardsPhase.Loaded, s.phase)
        assertEquals("DEMO-4821", s.info?.code); assertEquals(3, s.invites.size); assertTrue(s.rules!!.points.isNotEmpty())
        assertEquals(500L, s.summary?.balance?.minorUnits)
    }
}
