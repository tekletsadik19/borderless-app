package com.borderless.android

import com.borderless.android.chatpay.BillPhotoStatus
import com.borderless.android.chatpay.Waveform
import com.borderless.android.chatpay.ChatPayListModel
import com.borderless.android.chatpay.ChatPayMessage
import com.borderless.android.chatpay.ChatPayOrigin
import com.borderless.android.chatpay.ChatPayThreadModel
import com.borderless.android.chatpay.PreviewChatPayRepository
import com.borderless.android.chatpay.RequestStatus
import com.borderless.android.home.Money
import com.borderless.android.recipients.PreviewRecipientsRepository
import com.borderless.android.send.TransferPurpose
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class ChatPayTest {
    private fun repo() = PreviewChatPayRepository(PreviewRecipientsRepository(), latencyMs = 0)

    @Test fun `the demo opens with a request waiting on you and the list shows it first`() = runTest {
        val r = repo()
        val pending = r.pendingRequests().single()
        assertEquals("1", pending.recipientId)
        assertEquals(Money.eur(45_00), pending.request.amount)
        assertTrue(r.threads().first { it.recipientId == "1" }.needsAnswer)
    }

    @Test fun `groups need a name or members and are idempotent per key`() = runTest {
        val r = repo()
        val a = r.createGroup("Family", listOf("1", "2", "3"), "k")
        val b = r.createGroup("Family", listOf("1", "2", "3"), "k")
        assertEquals(a.id, b.id)
        assertTrue(a.isGroup)
        assertNull(a.recipientId)
        assertEquals("Family", a.displayName)
        assertEquals("Abebe Kebede, Marta Tesfaye", r.createGroup(null, listOf("1", "2"), "j").displayName)
        assertEquals(a.id, r.threads().first { it.id == a.id }.id)
    }

    @Test fun `sending shows the bubble at once then a reply arrives and the thread moves up`() = runTest {
        val scope = TestScope(StandardTestDispatcher(testScheduler))
        val m = ChatPayThreadModel(repo(), ChatPayOrigin.Recipient("2"), scope)
        m.load(); scope.advanceUntilIdle()
        m.setDraft("  Selam  ")
        assertTrue(m.state.value.canSend)
        m.sendDraft()
        assertEquals("", m.state.value.draft)
        assertTrue(m.state.value.recipientIsTyping)
        assertEquals("Selam", (m.state.value.thread!!.messages.single() as ChatPayMessage.Text).body)
        scope.advanceUntilIdle()
        assertFalse(m.state.value.recipientIsTyping)
        val msgs = m.state.value.thread!!.messages
        assertEquals(2, msgs.size)
        assertFalse(msgs[1].isMine)
    }

    @Test fun `blank drafts never send`() = runTest {
        val scope = TestScope(StandardTestDispatcher(testScheduler))
        val m = ChatPayThreadModel(repo(), ChatPayOrigin.Recipient("2"), scope)
        m.load(); scope.advanceUntilIdle()
        m.setDraft("   ")
        assertFalse(m.state.value.canSend)
        m.sendDraft(); scope.advanceUntilIdle()
        assertTrue(m.state.value.thread!!.messages.isEmpty())
    }

    @Test fun `declining records the reason and clears the pending request`() = runTest {
        val r = repo()
        val scope = TestScope(StandardTestDispatcher(testScheduler))
        val m = ChatPayThreadModel(r, ChatPayOrigin.Recipient("1"), scope)
        m.load(); scope.advanceUntilIdle()
        val req = m.state.value.thread!!.messages.single() as ChatPayMessage.MoneyRequest
        m.respond(req, approve = false, reason = "Next week"); scope.advanceUntilIdle()
        val after = m.state.value.thread!!.messages.single() as ChatPayMessage.MoneyRequest
        assertEquals(RequestStatus.Declined("Next week"), after.status)
        assertTrue(r.pendingRequests().isEmpty())
        assertFalse(m.state.value.thread!!.needsAnswer)
    }

    @Test fun `requesting money adds your own card and is not a request to answer`() = runTest {
        val r = repo()
        val scope = TestScope(StandardTestDispatcher(testScheduler))
        val m = ChatPayThreadModel(r, ChatPayOrigin.Recipient("3"), scope)
        m.load(); scope.advanceUntilIdle()
        m.requestMoney(Money.eur(20_00), TransferPurpose.Family); scope.advanceUntilIdle()
        val card = m.state.value.thread!!.messages.single() as ChatPayMessage.MoneyRequest
        assertTrue(card.isMine); assertEquals(RequestStatus.Pending, card.status)
        assertEquals(1, r.pendingRequests().size) // still only the seeded one
    }

    @Test fun `a group has no single person to request from`() = runTest {
        val r = repo()
        val g = r.createGroup(null, listOf("1", "2"), "g")
        val scope = TestScope(StandardTestDispatcher(testScheduler))
        val m = ChatPayThreadModel(r, ChatPayOrigin.Thread(g.id), scope)
        m.load(); scope.advanceUntilIdle()
        assertNull(m.recipientId)
        m.requestMoney(Money.eur(5_00), TransferPurpose.Gift); scope.advanceUntilIdle()
        assertTrue(m.state.value.thread!!.messages.isEmpty())
    }

    @Test fun `a transfer card posts once per transfer`() = runTest {
        val r = repo()
        r.postTransferCard("t9", "2"); r.postTransferCard("t9", "2")
        assertEquals(1, r.threadForRecipient("2").messages.size)
        assertEquals("thread-2", r.threads().first().id)
    }

    @Test fun `the list loads every thread`() = runTest {
        val scope = TestScope(StandardTestDispatcher(testScheduler))
        val m = ChatPayListModel(repo(), scope)
        assertTrue(m.state.value.loading)
        m.load(); scope.advanceUntilIdle()
        assertFalse(m.state.value.loading); assertEquals(4, m.state.value.threads.size)
        assertNotNull(m.createGroup("x", listOf("1", "2"))); scope.advanceUntilIdle()
        assertEquals(5, m.state.value.threads.size)
    }

    @Test fun `a bill photo attaches once, shows in the list and turns paid with the receipt reference`() = runTest {
        val r = repo()
        val scope = TestScope(StandardTestDispatcher(testScheduler))
        val m = ChatPayThreadModel(r, ChatPayOrigin.Recipient("3"), scope)
        m.load(); scope.advanceUntilIdle()
        m.attachBillPhoto(); scope.advanceUntilIdle()
        val photo = m.state.value.thread!!.messages.single() as ChatPayMessage.BillPhoto
        assertTrue(photo.isMine); assertEquals(BillPhotoStatus.Attached, photo.status); assertTrue(photo.filename.startsWith("IMG_"))
        m.markBillPaid(photo, "BP-1"); scope.advanceUntilIdle()
        assertEquals(BillPhotoStatus.Paid("BP-1"), (m.state.value.thread!!.messages.single() as ChatPayMessage.BillPhoto).status)
        // The same key never adds a second card.
        r.attachBillPhoto(photo.let { m.state.value.thread!!.id }, photo.id)
        assertEquals(1, r.threadById(m.state.value.thread!!.id).messages.size)
    }

    @Test fun `a voice note keeps its length and bars and moves the thread up`() = runTest {
        val r = repo()
        val scope = TestScope(StandardTestDispatcher(testScheduler))
        val m = ChatPayThreadModel(r, ChatPayOrigin.Recipient("2"), scope)
        m.load(); scope.advanceUntilIdle()
        m.attachVoiceNote("/tmp/x.m4a", 4_200, List(Waveform.BARS) { 0.5f }); scope.advanceUntilIdle()
        val note = m.state.value.thread!!.messages.single() as ChatPayMessage.VoiceNote
        assertEquals(4_200L, note.durationMs); assertEquals(Waveform.BARS, note.waveform.size)
        assertEquals("thread-2", r.threads().first().id)
    }

    @Test fun `waveform bars are scaled to the loudest slice and silence stays a quiet line`() {
        val bars = Waveform.bars(List(80) { if (it < 40) 1000 else 4000 })
        assertEquals(Waveform.BARS, bars.size); assertEquals(1f, bars.max(), 0f); assertEquals(0.25f, bars.first(), 0.001f)
        assertTrue(Waveform.bars(emptyList()).all { it == 0.1f })
        assertEquals(Waveform.BARS, Waveform.bars(listOf(3, 9)).size)
    }
}
