package com.borderless.android

import com.borderless.android.recipients.ConnectRecipientsClient
import com.borderless.android.recipients.RecipientError
import com.borderless.android.send.PayoutRail
import com.connectrpc.Code
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class ConnectRecipientsClientTest {
    @Test fun everyRailSurvivesTheRoundTrip() {
        for (rail in PayoutRail.entries) {
            assertEquals(rail, ConnectRecipientsClient.rail(ConnectRecipientsClient.proto(rail)))
        }
    }

    @Test fun serverCodesBecomeWhatTheScreensShow() {
        assertEquals(RecipientError.NameMismatch, ConnectRecipientsClient.errorFor(Code.FAILED_PRECONDITION))
        assertEquals(RecipientError.Duplicate, ConnectRecipientsClient.errorFor(Code.ALREADY_EXISTS))
        assertEquals(RecipientError.Network, ConnectRecipientsClient.errorFor(Code.UNAVAILABLE))
        assertEquals(RecipientError.Network, ConnectRecipientsClient.errorFor(null))
    }

    @Test fun anUnknownRailIsDropped() {
        assertNull(ConnectRecipientsClient.rail(com.borderless.recipients.v1.PayoutRail.PAYOUT_RAIL_UNSPECIFIED))
    }
}
