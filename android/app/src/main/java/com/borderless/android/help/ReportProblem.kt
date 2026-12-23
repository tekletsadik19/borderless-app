package com.borderless.android.help

import java.util.UUID
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

enum class ProblemCategory { MoneyNotReceived, WrongAmount, Unauthorised, AppBug, Other }

data class ProblemReport(val category: ProblemCategory, val transferId: String?, val description: String, val hasAttachment: Boolean)

interface SupportRepository {
    /** Files a report and returns its reference. Idempotent per [key], so a retry never opens a second case. */
    suspend fun report(report: ProblemReport, key: String): String
}

/** Simulated support desk. Same reference for the same key. */
class PreviewSupportRepository(private val failNext: () -> Boolean = { false }) : SupportRepository {
    private val cases = mutableMapOf<String, String>()
    override suspend fun report(report: ProblemReport, key: String): String {
        delay(900)
        if (failNext()) throw IllegalStateException("offline")
        return cases.getOrPut(key) { "BRD-" + UUID.randomUUID().toString().take(6).uppercase() }
    }
}

data class ReportState(
    val category: ProblemCategory? = null,
    val transferId: String? = null,
    val description: String = "",
    val hasAttachment: Boolean = false,
    val submitting: Boolean = false,
    val failed: Boolean = false,
    val reference: String? = null,
) {
    val trimmed get() = description.trim()
    val descriptionValid get() = trimmed.length in MIN_LENGTH..MAX_LENGTH
    val canSubmit get() = category != null && descriptionValid && !submitting && reference == null
    val report get() = category?.let { ProblemReport(it, transferId, trimmed, hasAttachment) }

    companion object { const val MIN_LENGTH = 20; const val MAX_LENGTH = 1000 }
}

/** Report a problem: category, optional transfer, description, optional screenshot flag, then a reference (iOS `ReportProblemViewModel`). */
class ReportModel(private val repo: SupportRepository, private val scope: CoroutineScope, transferId: String? = null) {
    private val mutable = MutableStateFlow(ReportState(transferId = transferId))
    val state: StateFlow<ReportState> = mutable.asStateFlow()
    /** Fixed for the life of the form so retries reuse one case. */
    private val key = UUID.randomUUID().toString()

    fun selectCategory(c: ProblemCategory) = mutable.update { it.copy(category = c) }
    fun selectTransfer(id: String?) = mutable.update { it.copy(transferId = id) }
    fun setDescription(text: String) = mutable.update { it.copy(description = text.take(ReportState.MAX_LENGTH)) }
    fun setAttachment(on: Boolean) = mutable.update { it.copy(hasAttachment = on) }

    fun submit() {
        val s = mutable.value
        val report = s.report ?: return
        if (!s.canSubmit) return
        mutable.update { it.copy(submitting = true, failed = false) }
        scope.launch {
            try {
                val ref = repo.report(report, key)
                mutable.update { it.copy(submitting = false, failed = false, reference = it.reference ?: ref) }
            } catch (e: CancellationException) { throw e } catch (_: Exception) {
                mutable.update { it.copy(submitting = false, failed = true) }
            }
        }
    }
}
