package com.borderless.android.chatpay

import com.borderless.android.home.Money
import com.borderless.android.recipients.RecipientsRepository
import com.borderless.android.send.TransferPurpose
import java.time.LocalDateTime
import java.util.UUID
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/** A message inside a thread: text, a live transfer card or a money request (iOS `ChatPayMessage`). */
sealed interface ChatPayMessage {
    val id: String
    val sentAt: LocalDateTime
    val isMine: Boolean

    data class Text(
        override val id: String = UUID.randomUUID().toString(), val body: String,
        override val sentAt: LocalDateTime = LocalDateTime.now(), override val isMine: Boolean, val senderName: String? = null,
    ) : ChatPayMessage

    data class TransferCard(
        override val id: String = UUID.randomUUID().toString(), val transferId: String,
        override val sentAt: LocalDateTime = LocalDateTime.now(), override val isMine: Boolean,
    ) : ChatPayMessage

    data class MoneyRequest(
        override val id: String = UUID.randomUUID().toString(), val requesterName: String, val amount: Money, val purpose: TransferPurpose,
        override val sentAt: LocalDateTime = LocalDateTime.now(), override val isMine: Boolean, val status: RequestStatus = RequestStatus.Pending,
    ) : ChatPayMessage

    /** A photographed bill (#39). Attaching is simulated, as on iOS; paying it runs the real Pay a Bill rules. */
    data class BillPhoto(
        override val id: String = UUID.randomUUID().toString(), val filename: String,
        override val sentAt: LocalDateTime = LocalDateTime.now(), override val isMine: Boolean, val status: BillPhotoStatus = BillPhotoStatus.Attached, val senderName: String? = null,
    ) : ChatPayMessage

    /** A recorded voice note: the file, how long it runs and the loudness bars drawn in its bubble. */
    data class VoiceNote(
        override val id: String = UUID.randomUUID().toString(), val filePath: String, val durationMs: Long, val waveform: List<Float>,
        override val sentAt: LocalDateTime = LocalDateTime.now(), override val isMine: Boolean, val senderName: String? = null,
    ) : ChatPayMessage
}

sealed interface BillPhotoStatus {
    data object Attached : BillPhotoStatus
    data class Paid(val reference: String) : BillPhotoStatus
}

sealed interface RequestStatus {
    data object Pending : RequestStatus
    data object Approved : RequestStatus
    data class Declined(val reason: String?) : RequestStatus
}

/** One thread: a 1:1 conversation with a recipient, or a family group of several. */
data class ChatPayThread(
    val id: String,
    val participantIds: List<String>,
    val participantNames: List<String>,
    val groupName: String? = null,
    val messages: List<ChatPayMessage> = emptyList(),
) {
    val isGroup get() = participantIds.size > 1
    val displayName get() = groupName ?: participantNames.joinToString(", ")
    /** The 1:1 partner's id, for callers that only deal in single recipients. */
    val recipientId get() = if (isGroup) null else participantIds.firstOrNull()

    /** Someone is waiting on you: shown in the accent colour in the list. */
    val needsAnswer get() = (messages.lastOrNull() as? ChatPayMessage.MoneyRequest)?.let { it.status == RequestStatus.Pending && !it.isMine } == true
}

data class PendingMoneyRequest(val recipientId: String, val request: ChatPayMessage.MoneyRequest)

class ChatPayException : Exception("network")

/** Where Chat Pay lives. The real implementation is the Connect `chatpay` service. */
interface ChatPayRepository {
    suspend fun threads(): List<ChatPayThread>
    /** The 1:1 thread with this person, created on first contact. */
    suspend fun threadForRecipient(recipientId: String): ChatPayThread
    suspend fun threadById(id: String): ChatPayThread
    /** A family group thread. Idempotent per [key]. */
    suspend fun createGroup(name: String?, participantIds: List<String>, key: String): ChatPayThread
    /** Idempotent per message [id], so a retry never duplicates. */
    suspend fun send(text: String, threadId: String, id: String)
    suspend fun postTransferCard(transferId: String, recipientId: String)
    suspend fun requestMoney(amount: Money, purpose: TransferPurpose, recipientId: String, key: String)
    suspend fun respond(requestId: String, recipientId: String, approve: Boolean, reason: String?)
    suspend fun pendingRequests(): List<PendingMoneyRequest>
    /** Attaches a simulated bill photo to a thread. Idempotent per [key]. */
    suspend fun attachBillPhoto(threadId: String, key: String)
    /** Marks a bill photo as paid once it has gone through the real Pay a Bill flow. */
    suspend fun markBillPhotoPaid(messageId: String, threadId: String, reference: String)
    /** Attaches a recorded voice note. Idempotent per [key]. */
    suspend fun attachVoiceNote(threadId: String, filePath: String, durationMs: Long, waveform: List<Float>, key: String)
}

/** Preview-only stand-in: a believable first request from the first recipient, and short simulated replies. */
class PreviewChatPayRepository(
    private val recipients: RecipientsRepository,
    private val now: () -> LocalDateTime = { LocalDateTime.now() },
    private val latencyMs: Long = 300,
) : ChatPayRepository {
    private val byId = LinkedHashMap<String, ChatPayThread>()
    private val applied = mutableSetOf<String>()
    private var seeded = false

    private suspend fun seed() {
        if (seeded) return
        seeded = true
        val list = recipients.list()
        list.forEach { r -> byId[oneToOne(r.id)] = ChatPayThread(oneToOne(r.id), listOf(r.id), listOf(r.displayName)) }
        list.firstOrNull()?.let { first ->
            val t = byId.getValue(oneToOne(first.id))
            byId[t.id] = t.copy(messages = listOf(ChatPayMessage.MoneyRequest(
                requesterName = first.displayName, amount = Money.eur(45_00), purpose = TransferPurpose.Education,
                sentAt = now().minusHours(1), isMine = false,
            )))
        }
    }

    private fun oneToOne(recipientId: String) = "thread-$recipientId"
    private fun promote(id: String) { byId.remove(id)?.let { val rest = LinkedHashMap(byId); byId.clear(); byId[id] = it; byId.putAll(rest) } }
    private fun update(id: String, f: (ChatPayThread) -> ChatPayThread) { byId[id]?.let { byId[id] = f(it) } }

    override suspend fun threads(): List<ChatPayThread> { seed(); return byId.values.toList() }

    override suspend fun threadForRecipient(recipientId: String): ChatPayThread {
        seed()
        byId[oneToOne(recipientId)]?.let { return it }
        val r = recipients.list().firstOrNull { it.id == recipientId } ?: throw ChatPayException()
        return ChatPayThread(oneToOne(r.id), listOf(r.id), listOf(r.displayName)).also { byId[it.id] = it; promote(it.id) }
    }

    override suspend fun threadById(id: String): ChatPayThread { seed(); return byId[id] ?: throw ChatPayException() }

    override suspend fun createGroup(name: String?, participantIds: List<String>, key: String): ChatPayThread {
        seed()
        val id = "group-$key"
        byId[id]?.let { return it }
        val all = recipients.list()
        val names = participantIds.mapNotNull { pid -> all.firstOrNull { it.id == pid }?.displayName }
        return ChatPayThread(id, participantIds, names, name).also { byId[id] = it; promote(id) }
    }

    override suspend fun send(text: String, threadId: String, id: String) {
        seed()
        val thread = byId[threadId] ?: throw ChatPayException()
        if (thread.messages.any { it.id == id }) return
        delay(latencyMs)
        update(threadId) { it.copy(messages = it.messages + ChatPayMessage.Text(id = id, body = text, sentAt = now(), isMine = true)) }
        promote(threadId)
        delay(latencyMs * 2)
        val after = byId.getValue(threadId)
        val replier = if (after.isGroup) after.participantNames.random() else after.participantNames.firstOrNull()
        val reply = REPLIES[Math.floorMod(text.hashCode(), REPLIES.size)]
        update(threadId) { it.copy(messages = it.messages + ChatPayMessage.Text(body = reply, sentAt = now(), isMine = false, senderName = if (after.isGroup) replier else null)) }
    }

    override suspend fun postTransferCard(transferId: String, recipientId: String) {
        seed()
        val tid = oneToOne(recipientId)
        val thread = byId[tid] ?: return
        if (thread.messages.any { it is ChatPayMessage.TransferCard && it.transferId == transferId }) return
        update(tid) { it.copy(messages = it.messages + ChatPayMessage.TransferCard(transferId = transferId, sentAt = now(), isMine = true)) }
        promote(tid)
    }

    override suspend fun requestMoney(amount: Money, purpose: TransferPurpose, recipientId: String, key: String) {
        seed()
        val tid = oneToOne(recipientId)
        if (byId[tid] == null) throw ChatPayException()
        if (!applied.add(key)) return
        delay(latencyMs)
        update(tid) { it.copy(messages = it.messages + ChatPayMessage.MoneyRequest(id = key, requesterName = "You", amount = amount, purpose = purpose, sentAt = now(), isMine = true)) }
        promote(tid)
    }

    override suspend fun respond(requestId: String, recipientId: String, approve: Boolean, reason: String?) {
        seed()
        val tid = oneToOne(recipientId)
        val thread = byId[tid] ?: throw ChatPayException()
        if (thread.messages.none { it.id == requestId && it is ChatPayMessage.MoneyRequest }) throw ChatPayException()
        update(tid) { t ->
            t.copy(messages = t.messages.map { m ->
                if (m.id == requestId && m is ChatPayMessage.MoneyRequest) m.copy(status = if (approve) RequestStatus.Approved else RequestStatus.Declined(reason)) else m
            })
        }
    }

    override suspend fun pendingRequests(): List<PendingMoneyRequest> {
        seed()
        return byId.values.flatMap { t ->
            val rid = t.recipientId ?: return@flatMap emptyList()
            t.messages.filterIsInstance<ChatPayMessage.MoneyRequest>().filter { !it.isMine && it.status == RequestStatus.Pending }.map { PendingMoneyRequest(rid, it) }
        }.sortedBy { it.request.sentAt }
    }

    override suspend fun attachBillPhoto(threadId: String, key: String) {
        seed()
        val thread = byId[threadId] ?: throw ChatPayException()
        if (thread.messages.any { it.id == key }) return
        val name = "IMG_%04d.jpg".format(Math.floorMod(key.hashCode(), 9000) + 1000)
        update(threadId) { it.copy(messages = it.messages + ChatPayMessage.BillPhoto(id = key, filename = name, sentAt = now(), isMine = true)) }
        promote(threadId)
    }

    override suspend fun markBillPhotoPaid(messageId: String, threadId: String, reference: String) {
        seed()
        if (byId[threadId]?.messages?.none { it.id == messageId && it is ChatPayMessage.BillPhoto } != false) throw ChatPayException()
        update(threadId) { t -> t.copy(messages = t.messages.map { m -> if (m.id == messageId && m is ChatPayMessage.BillPhoto) m.copy(status = BillPhotoStatus.Paid(reference)) else m }) }
    }

    override suspend fun attachVoiceNote(threadId: String, filePath: String, durationMs: Long, waveform: List<Float>, key: String) {
        seed()
        val thread = byId[threadId] ?: throw ChatPayException()
        if (thread.messages.any { it.id == key }) return
        update(threadId) { it.copy(messages = it.messages + ChatPayMessage.VoiceNote(id = key, filePath = filePath, durationMs = durationMs, waveform = waveform, sentAt = now(), isMine = true)) }
        promote(threadId)
    }

    private companion object {
        val REPLIES = listOf("Thank you so much!", "Got it, I'll let you know when it arrives.", "Selam! Received your message.", "Beka, noted.")
    }
}

/** Where a thread came from: a saved recipient always means their 1:1 thread; the list opens a thread by id. */
sealed interface ChatPayOrigin {
    data class Recipient(val id: String) : ChatPayOrigin
    data class Thread(val id: String) : ChatPayOrigin
}

data class ChatPayThreadState(val thread: ChatPayThread? = null, val draft: String = "", val recipientIsTyping: Boolean = false) {
    val canSend get() = draft.isNotBlank()
}

/** One open thread (iOS `ChatPayThreadViewModel`). */
class ChatPayThreadModel(private val repo: ChatPayRepository, private val origin: ChatPayOrigin, private val scope: CoroutineScope) {
    private val mutable = MutableStateFlow(ChatPayThreadState())
    val state: StateFlow<ChatPayThreadState> = mutable.asStateFlow()

    /** Only a 1:1 thread has one other person to request from or answer. */
    val recipientId: String? get() = (origin as? ChatPayOrigin.Recipient)?.id ?: mutable.value.thread?.recipientId

    fun load() { scope.launch { reload() } }

    private suspend fun reload() {
        val t = try {
            when (origin) { is ChatPayOrigin.Recipient -> repo.threadForRecipient(origin.id); is ChatPayOrigin.Thread -> repo.threadById(origin.id) }
        } catch (e: CancellationException) { throw e } catch (_: Exception) { null }
        if (t != null) mutable.update { it.copy(thread = t) }
    }

    fun setDraft(text: String) = mutable.update { it.copy(draft = text) }

    /** Shows the bubble the instant it is tapped; a typing line covers the wait for the reply. */
    fun sendDraft() {
        val text = mutable.value.draft.trim()
        val thread = mutable.value.thread ?: return
        if (text.isEmpty()) return
        val id = UUID.randomUUID().toString()
        mutable.update { it.copy(draft = "", recipientIsTyping = true, thread = thread.copy(messages = thread.messages + ChatPayMessage.Text(id = id, body = text, isMine = true))) }
        scope.launch {
            try { repo.send(text, thread.id, id) } catch (e: CancellationException) { throw e } catch (_: Exception) { }
            mutable.update { it.copy(recipientIsTyping = false) }
            reload()
        }
    }

    fun attachBillPhoto() {
        val thread = mutable.value.thread ?: return
        scope.launch {
            try { repo.attachBillPhoto(thread.id, UUID.randomUUID().toString()) } catch (e: CancellationException) { throw e } catch (_: Exception) { }
            reload()
        }
    }

    /** Called once the bill has been paid through Pay a Bill: the card turns to Paid with the receipt reference. */
    fun markBillPaid(photo: ChatPayMessage.BillPhoto, reference: String) {
        val thread = mutable.value.thread ?: return
        scope.launch {
            try { repo.markBillPhotoPaid(photo.id, thread.id, reference) } catch (e: CancellationException) { throw e } catch (_: Exception) { }
            reload()
        }
    }

    fun attachVoiceNote(filePath: String, durationMs: Long, waveform: List<Float>) {
        val thread = mutable.value.thread ?: return
        scope.launch {
            try { repo.attachVoiceNote(thread.id, filePath, durationMs, waveform, UUID.randomUUID().toString()) } catch (e: CancellationException) { throw e } catch (_: Exception) { }
            reload()
        }
    }

    /** Declining, or approving without opening Send, both just record the answer; approving into Send is the caller's. */
    fun respond(request: ChatPayMessage.MoneyRequest, approve: Boolean, reason: String? = null) {
        val rid = recipientId ?: return
        scope.launch {
            try { repo.respond(request.id, rid, approve, reason) } catch (e: CancellationException) { throw e } catch (_: Exception) { }
            reload()
        }
    }

    fun requestMoney(amount: Money, purpose: TransferPurpose) {
        val rid = recipientId ?: return
        scope.launch {
            try { repo.requestMoney(amount, purpose, rid, UUID.randomUUID().toString()) } catch (e: CancellationException) { throw e } catch (_: Exception) { }
            reload()
        }
    }
}

/** Every thread: the entry point into Chat Pay. */
class ChatPayListModel(private val repo: ChatPayRepository, private val scope: CoroutineScope) {
    data class State(val threads: List<ChatPayThread> = emptyList(), val loading: Boolean = true)
    private val mutable = MutableStateFlow(State())
    val state: StateFlow<State> = mutable.asStateFlow()

    fun load() {
        scope.launch {
            val list = try { repo.threads() } catch (e: CancellationException) { throw e } catch (_: Exception) { emptyList() }
            mutable.value = State(list, false)
        }
    }

    /** A fresh key per call: tapping Create twice returns the thread already made only if the key repeats. */
    suspend fun createGroup(name: String?, participantIds: List<String>): ChatPayThread? {
        val t = try { repo.createGroup(name, participantIds, UUID.randomUUID().toString()) } catch (e: CancellationException) { throw e } catch (_: Exception) { return null }
        load()
        return t
    }
}
