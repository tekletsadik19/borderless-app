package com.borderless.android.support

import android.content.Context
import java.util.UUID
import kotlinx.coroutines.delay
import org.json.JSONArray
import org.json.JSONObject

enum class Sender { User, Agent }
enum class Delivery { Sending, Sent, Failed }

/** One line in the support conversation (iOS `ChatMessage`). */
data class ChatMessage(
    val id: String = UUID.randomUUID().toString(),
    val sender: Sender,
    val text: String,
    val delivery: Delivery = Delivery.Sent,
    /** The transfer this message is about, so the agent sees which one. */
    val transferId: String? = null,
)

class ChatException : Exception("network")

/** Where support messages go. The real implementation is the `chat/v1` Connect service, with replies pushed. */
interface ChatClient {
    /** Delivers a message. Idempotent per [key], so a retry never duplicates it. */
    suspend fun send(text: String, transferId: String?, key: String)
    /** The person's answer. The demo build scripts it; the real one is pushed. */
    suspend fun reply(text: String, transferId: String?): ChatMessage
}

/** Simulated support desk. [failures] makes the first N sends throw, for retry tests. */
class StubChatClient(private var failures: Int = 0, private val latencyMs: Long = 900) : ChatClient {
    override suspend fun send(text: String, transferId: String?, key: String) {
        delay(latencyMs / 3)
        if (failures > 0) { failures--; throw ChatException() }
    }

    override suspend fun reply(text: String, transferId: String?): ChatMessage {
        delay(latencyMs * 2)
        val about = transferId?.let { " I can see the transfer you're asking about (ref ${it.take(8).uppercase()})." }.orEmpty()
        return ChatMessage(sender = Sender.Agent, text = "Thanks for telling me.$about I'm looking into it now and will write back here.", transferId = transferId)
    }

    companion object {
        const val GREETING = "Selam, I'm Hana from Borderless support. You're talking to a person. What can I help with?"
    }
}

/** Keeps the conversation across launches. Behind an interface so tests stay in memory. */
interface ChatStore {
    fun load(): List<ChatMessage>
    fun save(messages: List<ChatMessage>)
}

class MemoryChatStore : ChatStore {
    private var messages = emptyList<ChatMessage>()
    override fun load() = messages
    override fun save(messages: List<ChatMessage>) { this.messages = messages }
}

class PrefsChatStore(context: Context) : ChatStore {
    private val sp = context.applicationContext.getSharedPreferences("borderless.support", Context.MODE_PRIVATE)

    override fun load(): List<ChatMessage> = runCatching {
        val a = JSONArray(sp.getString(KEY, null) ?: return emptyList())
        List(a.length()) { i ->
            a.getJSONObject(i).let {
                ChatMessage(
                    it.getString("id"), Sender.valueOf(it.getString("sender")), it.getString("text"),
                    // A message still "sending" when the app died never arrived.
                    Delivery.valueOf(it.getString("delivery")).let { d -> if (d == Delivery.Sending) Delivery.Failed else d },
                    it.optString("transferId").ifEmpty { null },
                )
            }
        }
    }.getOrDefault(emptyList())

    override fun save(messages: List<ChatMessage>) {
        val a = JSONArray()
        messages.forEach { m ->
            a.put(JSONObject().put("id", m.id).put("sender", m.sender.name).put("text", m.text).put("delivery", m.delivery.name).put("transferId", m.transferId ?: ""))
        }
        sp.edit().putString(KEY, a.toString()).apply()
    }

    private companion object { const val KEY = "messages" }
}
