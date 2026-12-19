package com.borderless.android

import com.borderless.android.send.TrackerMark.*
import com.borderless.android.send.TrackerStage.*
import com.borderless.android.send.TrackerTimeline
import com.borderless.android.send.TransferStatus
import org.junit.Assert.assertEquals
import org.junit.Test

class TrackerTimelineTest {
    private fun marks(s: TransferStatus) = com.borderless.android.send.TrackerStage.entries.map { TrackerTimeline.mark(it, s) }

    @Test fun `a delivered transfer completes every step`() = assertEquals(listOf(Done, Done, Done, Done), marks(TransferStatus.Delivered))

    @Test fun `collecting the payment is the active step first`() = assertEquals(listOf(Done, Active, Pending, Pending), marks(TransferStatus.Created))

    @Test fun `once paid, sending is the active step`() {
        assertEquals(listOf(Done, Done, Active, Pending), marks(TransferStatus.Paid))
        assertEquals(listOf(Done, Done, Active, Pending), marks(TransferStatus.Sending))
    }

    @Test fun `a failed payout fails only the sending step`() = assertEquals(listOf(Done, Done, Failed, Pending), marks(TransferStatus.Failed))

    @Test fun `a cancel claims no step at all`() = assertEquals(listOf(Pending, Pending, Pending, Pending), marks(TransferStatus.Cancelled))
}
