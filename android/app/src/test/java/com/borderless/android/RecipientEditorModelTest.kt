package com.borderless.android

import com.borderless.android.recipients.EditorFailure
import com.borderless.android.recipients.NameCheck
import com.borderless.android.recipients.PreviewRecipientsRepository
import com.borderless.android.recipients.RecipientEditorModel
import com.borderless.android.recipients.RecipientError
import com.borderless.android.recipients.RecipientException
import com.borderless.android.recipients.RecipientsRepository
import com.borderless.android.send.CashPickupLocation
import com.borderless.android.send.PayoutRail
import com.borderless.android.send.Recipient
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

private class FakeRepo(var nameFor: (String) -> String? = { "SELAM GIRMA" }, var failCheck: Boolean = false, var addError: RecipientError? = null) : RecipientsRepository {
    override suspend fun list() = emptyList<Recipient>()
    override suspend fun checkName(rail: PayoutRail, accountReference: String): String? {
        if (failCheck) error("offline")
        return nameFor(accountReference)
    }
    override suspend fun add(rail: PayoutRail, accountReference: String, displayName: String, confirmedResolvedName: String): Recipient {
        addError?.let { throw RecipientException(it) }
        return Recipient("new", displayName, confirmedResolvedName, rail, accountReference)
    }
    override suspend fun rename(id: String, displayName: String) = error("unused")
    override suspend fun remove(id: String) = error("unused")
}

class RecipientEditorModelTest {
    private val saved = listOf(Recipient("1", "Mom", "ABEBE KEBEDE", PayoutRail.Telebirr, "0911223344"))
    private fun model(repo: RecipientsRepository = FakeRepo(), existing: List<Recipient> = saved) =
        RecipientEditorModel(repo, existing, CoroutineScope(Dispatchers.Unconfined))

    @Test fun `non-digits are stripped and the number is capped`() {
        val m = model()
        m.setReference("09a1-12 23")
        assertEquals("0911223", m.state.value.reference)
        m.setReference("1".repeat(30))
        assertEquals(RecipientEditorModel.MAX_DIGITS, m.state.value.reference.length)
    }

    @Test fun `the name is checked once the number is long enough`() = runBlocking {
        val m = model()
        m.setReference("0922334455".take(8))
        assertEquals(NameCheck.Idle, m.state.value.nameCheck)
        m.setReference("092233445")
        m.settle()
        assertEquals(NameCheck.Found("SELAM GIRMA"), m.state.value.nameCheck)
    }

    @Test fun `an unknown account and an offline check are told apart`() = runBlocking {
        val m = model(FakeRepo(nameFor = { null }))
        m.setReference("0922334455"); m.settle()
        assertEquals(NameCheck.NotFound, m.state.value.nameCheck)
        val offline = model(FakeRepo(failCheck = true))
        offline.setReference("0922334455"); offline.settle()
        assertEquals(NameCheck.Failed, offline.state.value.nameCheck)
    }

    @Test fun `an already saved account is rejected without asking the network`() {
        val m = model(FakeRepo(failCheck = true))
        m.setReference("0911223344")
        assertEquals(EditorFailure.Duplicate("Mom"), m.state.value.failure)
        assertEquals(NameCheck.Idle, m.state.value.nameCheck)
    }

    @Test fun `the same number on another rail is a different recipient`() = runBlocking {
        val m = model()
        m.selectRail(PayoutRail.CbeBirr)
        m.setReference("0911223344"); m.settle()
        assertNull(m.state.value.failure)
        assertTrue(m.state.value.nameCheck is NameCheck.Found)
    }

    @Test fun `save needs a confirmed name and a nickname`() = runBlocking {
        val m = model()
        m.setReference("0922334455"); m.settle()
        assertFalse(m.state.value.canSave)
        assertNull(m.save())
        m.setDisplayName("  Selam  ")
        assertTrue(m.state.value.canSave)
        val r = m.save()
        assertNotNull(r)
        assertEquals("Selam", r!!.displayName)
        assertEquals("SELAM GIRMA", r.resolvedName)
    }

    @Test fun `a name that changed since the check is reported`() = runBlocking {
        val m = model(FakeRepo(addError = RecipientError.NameMismatch))
        m.setReference("0922334455"); m.settle(); m.setDisplayName("Selam")
        assertNull(m.save())
        assertEquals(EditorFailure.NameChanged, m.state.value.failure)
        assertFalse(m.state.value.isSaving)
    }

    @Test fun `cash pickup needs a location and the recipient's own name, with no network check`() {
        val m = model(FakeRepo(failCheck = true))
        m.selectRail(PayoutRail.CashPickup)
        m.setPickupName("Tigist Alemayehu")
        assertEquals(NameCheck.Idle, m.state.value.nameCheck)
        m.selectPickupLocation(CashPickupLocation.Mekelle)
        assertEquals(NameCheck.Found("Tigist Alemayehu"), m.state.value.nameCheck)
        assertEquals("mekelle", m.state.value.reference)
    }

    @Test fun `leaving cash pickup clears its location and name`() {
        val m = model()
        m.selectRail(PayoutRail.CashPickup)
        m.selectPickupLocation(CashPickupLocation.Adama); m.setPickupName("Tigist")
        m.selectRail(PayoutRail.Telebirr)
        assertEquals("", m.state.value.reference)
        assertNull(m.state.value.pickupLocation)
        assertEquals("", m.state.value.pickupName)
    }

    @Test fun `the preview fixture resolves names and rejects duplicates`() = runBlocking {
        val repo = PreviewRecipientsRepository()
        assertNull(repo.checkName(PayoutRail.Telebirr, "0900000000"))
        val name = repo.checkName(PayoutRail.Telebirr, "0900000003")!!
        repo.add(PayoutRail.Telebirr, "0900000003", "Cousin", name)
        val dup = runCatching { repo.add(PayoutRail.Telebirr, "0900000003", "Again", name) }.exceptionOrNull() as RecipientException
        assertEquals(RecipientError.Duplicate, dup.error)
    }
}
