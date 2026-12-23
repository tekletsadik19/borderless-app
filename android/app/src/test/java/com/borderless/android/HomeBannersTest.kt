package com.borderless.android

import com.borderless.android.home.HomeCampaign
import com.borderless.android.home.HomePromo
import com.borderless.android.home.PreviewHomeRepository
import com.borderless.android.home.liveTransfer
import java.time.LocalDate
import java.time.LocalDateTime
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class HomeBannersTest {
    @Test fun campaignShowsOnlyInTheTenDaysBeforeTheHoliday() {
        assertNull(HomeCampaign.upcoming(LocalDate.of(2026, 12, 19)))
        assertEquals("genna-2027", HomeCampaign.upcoming(LocalDate.of(2026, 12, 28))?.id)
        assertEquals("genna-2027", HomeCampaign.upcoming(LocalDate.of(2027, 1, 7))?.id)
        assertNull(HomeCampaign.upcoming(LocalDate.of(2027, 1, 8)))
    }

    @Test fun oneNudgeAtATimeAndNeverBeforeVerification() {
        val campaign = HomeCampaign.upcoming(LocalDate.of(2027, 1, 1))
        assertNull(HomePromo.next(false, campaign, emptySet()))
        assertTrue(HomePromo.next(true, campaign, emptySet()) is HomePromo.Campaign)
        assertEquals(HomePromo.Invite, HomePromo.next(true, campaign, setOf("genna-2027")))
        assertEquals(HomePromo.Invite, HomePromo.next(true, null, emptySet()))
        assertNull(HomePromo.next(true, campaign, setOf("genna-2027", "invite")))
    }

    @Test fun liveTransferIsTheNewestInProgress() {
        val data = runBlocking { PreviewHomeRepository(LocalDateTime.of(2026, 12, 19, 9, 0)).load() }
        assertEquals("t1", liveTransfer(data.transfers)?.id)
        assertNull(liveTransfer(data.transfers.drop(1)))
    }
}
