package com.borderless.android

import com.borderless.android.support.ChatViewModel
import com.borderless.android.support.Delivery
import com.borderless.android.support.MemoryChatStore
import com.borderless.android.support.Sender
import com.borderless.android.support.StubChatClient
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ChatViewModelTest {
    private fun model(failures: Int = 0, store: MemoryChatStore = MemoryChatStore(), transfer: String? = null) =
        ChatViewModel(StubChatClient(failures, latencyMs = 3), store, CoroutineScope(Dispatchers.Default), transferId = transfer)

    @Test fun `a new conversation opens with the agent's greeting`() {
        val m = model()
        assertEquals(1, m.state.value.messages.size)
        assertEquals(Sender.Agent, m.state.value.messages[0].sender)
    }

    @Test fun `blank drafts cannot be sent`() {
        val m = model()
        m.setDraft("   ")
        assertFalse(m.state.value.canSend)
        m.sendDraft()
        assertEquals(1, m.state.value.messages.size)
    }

    @Test fun `a sent message is delivered and the agent replies`() = runBlocking {
        val m = model()
        m.setDraft("  Where is my money?  "); m.sendDraft()
        assertEquals("", m.state.value.draft)
        assertEquals(Delivery.Sending, m.state.value.messages.last().delivery)
        m.settle()
        val msgs = m.state.value.messages
        assertEquals(3, msgs.size)
        assertEquals("Where is my money?", msgs[1].text)
        assertEquals(Delivery.Sent, msgs[1].delivery)
        assertEquals(Sender.Agent, msgs[2].sender)
        assertFalse(m.state.value.agentIsTyping)
    }

    @Test fun `a failed send can be retried without duplicating the message`() = runBlocking {
        val m = model(failures = 1)
        m.setDraft("Help"); m.sendDraft(); m.settle()
        val failed = m.state.value.messages[1]
        assertEquals(Delivery.Failed, failed.delivery)
        assertEquals(2, m.state.value.messages.size)
        m.retry(failed.id); m.settle()
        assertEquals(3, m.state.value.messages.size)
        assertEquals(Delivery.Sent, m.state.value.messages[1].delivery)
    }

    @Test fun `messages about a transfer carry its id and the reply names it`() = runBlocking {
        val m = model(transfer = "abcdef123456")
        m.setDraft("Late"); m.sendDraft(); m.settle()
        assertEquals("abcdef123456", m.state.value.messages[1].transferId)
        assertTrue(m.state.value.messages.last().text.contains("ABCDEF12"))
    }

    @Test fun `the conversation is restored from the store`() = runBlocking {
        val store = MemoryChatStore()
        val first = model(store = store)
        first.setDraft("Hi"); first.sendDraft(); first.settle()
        assertEquals(3, model(store = store).state.value.messages.size)
    }
}
