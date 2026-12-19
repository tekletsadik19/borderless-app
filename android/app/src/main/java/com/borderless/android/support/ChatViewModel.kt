package com.borderless.android.support

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

data class ChatState(
    val messages: List<ChatMessage>,
    val agentIsTyping: Boolean = false,
    val draft: String = "",
) {
    val canSend: Boolean get() = draft.isNotBlank()
}

/** Support chat state (iOS `ChatViewModel`): optimistic send, per-message delivery, retry, a scripted agent reply. */
class ChatViewModel(
    private val client: ChatClient,
    private val store: ChatStore,
    private val scope: CoroutineScope,
    val transferId: String? = null,
    val transferSummary: String? = null,
) {
    private val mutable = MutableStateFlow(ChatState(store.load().ifEmpty { listOf(ChatMessage(sender = Sender.Agent, text = StubChatClient.GREETING)) }))
    val state: StateFlow<ChatState> = mutable.asStateFlow()
    private var last: Job? = null

    fun setDraft(text: String) = mutable.update { it.copy(draft = text) }

    fun sendDraft() {
        val text = mutable.value.draft.trim()
        if (text.isEmpty()) return
        val message = ChatMessage(sender = Sender.User, text = text, delivery = Delivery.Sending, transferId = transferId)
        mutable.update { it.copy(draft = "", messages = it.messages + message) }
        deliver(message)
    }

    fun retry(id: String) {
        val m = mutable.value.messages.firstOrNull { it.id == id && it.delivery == Delivery.Failed } ?: return
        mark(id, Delivery.Sending)
        deliver(m.copy(delivery = Delivery.Sending))
    }

    /** Waits for the in-flight send and reply. For tests. */
    suspend fun settle() { last?.join() }

    private fun deliver(message: ChatMessage) {
        last = scope.launch {
            try {
                client.send(message.text, message.transferId, message.id)
                mark(message.id, Delivery.Sent)
            } catch (e: CancellationException) { throw e } catch (_: Exception) {
                mark(message.id, Delivery.Failed)
                return@launch
            }
            mutable.update { it.copy(agentIsTyping = true) }
            val reply = try { client.reply(message.text, message.transferId) } finally { mutable.update { it.copy(agentIsTyping = false) } }
            mutable.update { it.copy(messages = it.messages + reply) }
            store.save(mutable.value.messages)
        }
    }

    private fun mark(id: String, delivery: Delivery) {
        mutable.update { s -> s.copy(messages = s.messages.map { if (it.id == id) it.copy(delivery = delivery) else it }) }
        store.save(mutable.value.messages)
    }

    companion object {
        /** Shown at all times: the sender always knows how long to expect. */
        const val RESPONSE_TIME = "A person usually replies within 5 minutes, 8am to 10pm."
    }
}
