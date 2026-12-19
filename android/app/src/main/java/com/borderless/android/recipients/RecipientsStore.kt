package com.borderless.android.recipients

import com.borderless.android.send.Recipient
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

data class RecipientsState(val recipients: List<Recipient> = emptyList(), val loaded: Boolean = false, val loadFailed: Boolean = false)

/** The saved-recipient list shared by Home, Recipients and Send, so an add or delete shows everywhere. */
class RecipientsStore(val repository: RecipientsRepository, private val scope: CoroutineScope) {
    private val mutable = MutableStateFlow(RecipientsState())
    val state: StateFlow<RecipientsState> = mutable.asStateFlow()

    fun load(force: Boolean = false) {
        if (mutable.value.loaded && !force) return
        scope.launch {
            try {
                val list = repository.list()
                mutable.value = RecipientsState(list, loaded = true)
            } catch (e: CancellationException) { throw e } catch (_: Exception) {
                mutable.value = mutable.value.copy(loaded = true, loadFailed = true)
            }
        }
    }

    suspend fun rename(id: String, name: String): Boolean = attempt { repository.rename(id, name) }
    suspend fun remove(id: String): Boolean = attempt { repository.remove(id) }

    private suspend fun attempt(block: suspend () -> Unit): Boolean = try {
        block(); load(force = true); true
    } catch (e: CancellationException) { throw e } catch (_: Exception) { false }
}
