package com.borderless.android.recipients

import com.borderless.android.send.CashPickupLocation
import com.borderless.android.send.PayoutRail
import com.borderless.android.send.Recipient
import com.borderless.android.home.Money
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

sealed interface NameCheck {
    data object Idle : NameCheck
    data object Checking : NameCheck
    data class Found(val name: String) : NameCheck
    data object NotFound : NameCheck
    data object Failed : NameCheck
}

sealed interface EditorFailure {
    data object Network : EditorFailure
    data object NameChanged : EditorFailure
    data class Duplicate(val savedAs: String) : EditorFailure
}

data class EditorState(
    val rail: PayoutRail = PayoutRail.Telebirr,
    val reference: String = "",
    val nameCheck: NameCheck = NameCheck.Idle,
    val isSaving: Boolean = false,
    val failure: EditorFailure? = null,
    val displayName: String = "",
    val pickupLocation: CashPickupLocation? = null,
    val pickupName: String = "",
) {
    val resolvedName: String? get() = (nameCheck as? NameCheck.Found)?.name
    val canSave: Boolean get() = resolvedName != null && displayName.trim().isNotEmpty() && failure == null && !isSaving
}

/**
 * Adding a saved recipient: pick a rail, type the account number, see the name the payout network has on file,
 * then give them a name you recognise. Nothing can be saved until the name is confirmed. Mirrors iOS `RecipientEditorModel`.
 */
class RecipientEditorModel(
    private val repository: RecipientsRepository,
    private val existing: List<Recipient>,
    private val scope: CoroutineScope,
) {
    private val mutable = MutableStateFlow(EditorState())
    val state: StateFlow<EditorState> = mutable.asStateFlow()
    private var checkJob: Job? = null

    fun selectRail(new: PayoutRail) {
        val s = mutable.value
        if (new == s.rail) return
        // A number typed for one wallet can still be valid on another (same phone), so it is kept and rechecked.
        // A pickup location or its self-declared name never carries across a rail change.
        val resets = new == PayoutRail.CashPickup || s.rail == PayoutRail.CashPickup
        mutable.value = s.copy(rail = new, reference = if (resets) "" else s.reference, pickupLocation = if (resets) null else s.pickupLocation, pickupName = if (resets) "" else s.pickupName)
        recheck()
    }

    fun setReference(raw: String) {
        val digits = raw.filter { it in '0'..'9' }.take(MAX_DIGITS)
        if (digits == mutable.value.reference) return
        mutable.update { it.copy(reference = digits) }
        recheck()
    }

    fun selectPickupLocation(location: CashPickupLocation) {
        mutable.update { it.copy(pickupLocation = location, reference = location.id) }
        updatePickupNameCheck()
    }

    fun setPickupName(raw: String) {
        mutable.update { it.copy(pickupName = raw.take(MAX_NAME)) }
        updatePickupNameCheck()
    }

    fun setDisplayName(raw: String) = mutable.update { it.copy(displayName = raw.take(MAX_NAME)) }

    private fun updatePickupNameCheck() {
        val s = mutable.value
        if (s.rail != PayoutRail.CashPickup) return
        val trimmed = s.pickupName.trim()
        if (trimmed.isEmpty() || s.pickupLocation == null) { mutable.value = s.copy(failure = null, nameCheck = NameCheck.Idle); return }
        val dup = existing.firstOrNull { it.rail == s.rail && it.accountReference == s.reference }
        mutable.value = if (dup != null) s.copy(failure = EditorFailure.Duplicate(dup.displayName), nameCheck = NameCheck.Idle)
        else s.copy(failure = null, nameCheck = NameCheck.Found(trimmed))
    }

    /** Runs the name check for the current rail and number. A slow answer for a number that has since changed is ignored. */
    private fun recheck() {
        checkJob?.cancel()
        val s = mutable.value.copy(failure = null, nameCheck = NameCheck.Idle)
        mutable.value = s
        if (s.reference.length < MIN_DIGITS || s.rail == PayoutRail.CashPickup) return
        existing.firstOrNull { it.rail == s.rail && it.accountReference == s.reference }?.let {
            mutable.value = s.copy(failure = EditorFailure.Duplicate(it.displayName)); return
        }
        mutable.value = s.copy(nameCheck = NameCheck.Checking)
        val rail = s.rail; val reference = s.reference
        checkJob = scope.launch {
            val result = try {
                repository.checkName(rail, reference)?.let { NameCheck.Found(it) } ?: NameCheck.NotFound
            } catch (e: CancellationException) { throw e } catch (_: Exception) { NameCheck.Failed }
            mutable.update { if (it.rail == rail && it.reference == reference) it.copy(nameCheck = result) else it }
        }
    }

    /** Waits for an in-flight check: for tests, and for Save right after typing. */
    suspend fun settle() { checkJob?.join() }

    suspend fun save(): Recipient? {
        val s = mutable.value
        val resolved = s.resolvedName
        if (!s.canSave || resolved == null) return null
        mutable.update { it.copy(isSaving = true, failure = null) }
        return try {
            repository.add(s.rail, s.reference, s.displayName.trim(), resolved)
        } catch (e: CancellationException) { throw e } catch (e: RecipientException) {
            mutable.update {
                it.copy(failure = when (e.error) {
                    RecipientError.NameMismatch -> EditorFailure.NameChanged
                    RecipientError.Duplicate -> EditorFailure.Duplicate(existing.firstOrNull { r -> r.rail == s.rail && r.accountReference == s.reference }?.displayName ?: s.displayName.trim())
                    RecipientError.Network -> EditorFailure.Network
                })
            }
            null
        } catch (_: Exception) {
            mutable.update { it.copy(failure = EditorFailure.Network) }
            null
        } finally {
            mutable.update { it.copy(isSaving = false) }
        }
    }

    companion object {
        const val MIN_DIGITS = 9
        const val MAX_DIGITS = 15
        const val MAX_NAME = 40
    }
}

/** The slice of a past transfer the Recipients tab needs. Newest first, as Home lists them. */
data class RecipientTransfer(val recipientName: String, val send: Money, val whenLabel: String, val delivered: Boolean)

/** What the sender has done with one saved person, from their transfer history (matched on the name they used). */
data class RecipientStats(val completedCount: Int, val last: RecipientTransfer?) {
    companion object {
        fun summarize(recipient: Recipient, transfers: List<RecipientTransfer>): RecipientStats {
            val mine = transfers.filter { it.recipientName == recipient.displayName }
            return RecipientStats(mine.count { it.delivered }, mine.firstOrNull())
        }
    }
}
