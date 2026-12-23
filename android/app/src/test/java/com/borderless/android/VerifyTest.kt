package com.borderless.android

import com.borderless.android.profile.*
import com.borderless.android.settings.VerificationStatus
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class VerifyTest {
    private fun kotlinx.coroutines.test.TestScope.model(outcome: KycOutcome = KycOutcome.Approved) =
        VerifyModel(PreviewKycRepository(outcome), TestScope(StandardTestDispatcher(testScheduler)))

    @Test fun `the happy path goes intro, document, photo, selfie, checking, approved`() = runTest {
        val m = model()
        m.verifyNow(); assertEquals(VerifyStep.DocumentType, m.state.value.step)
        m.select(KycDocument.Passport); advanceUntilIdle()
        assertEquals(VerifyStep.CaptureDocument, m.state.value.step)
        m.photoCaptured(byteArrayOf(1)); advanceUntilIdle()
        assertEquals(VerifyStep.CaptureSelfie, m.state.value.step)
        m.photoCaptured(byteArrayOf(1)); advanceUntilIdle()
        assertEquals(VerifyStep.Result, m.state.value.step)
        assertEquals(VerificationStatus.Verified, m.state.value.resultingStatus)
    }

    @Test fun `a review outcome records pending and a rejection records nothing`() = runTest {
        assertEquals(VerificationStatus.Pending, VerifyState(outcome = KycOutcome.NeedsReview).resultingStatus)
        assertNull(VerifyState(outcome = KycOutcome.Rejected).resultingStatus)
        assertNull(VerifyState().resultingStatus)
    }

    @Test fun `retry after a rejection goes back to choosing a document`() = runTest {
        val m = model(KycOutcome.Rejected)
        m.verifyNow(); m.select(KycDocument.IdCard); advanceUntilIdle()
        m.photoCaptured(byteArrayOf(1)); advanceUntilIdle(); m.photoCaptured(byteArrayOf(1)); advanceUntilIdle()
        m.retry()
        assertEquals(VerifyStep.DocumentType, m.state.value.step)
        assertNull(m.state.value.sessionId)
    }

    @Test fun `a photo is ignored while another upload is running`() = runTest {
        val m = model()
        m.verifyNow(); m.select(KycDocument.Passport); advanceUntilIdle()
        m.photoCaptured(byteArrayOf(1)); m.photoCaptured(byteArrayOf(2)); advanceUntilIdle()
        assertEquals(VerifyStep.CaptureSelfie, m.state.value.step)
    }
}
