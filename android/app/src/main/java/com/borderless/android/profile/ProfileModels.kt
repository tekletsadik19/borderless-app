package com.borderless.android.profile

import com.borderless.android.settings.VerificationStatus
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

enum class KycDocument { Passport, IdCard, ResidencePermit }
enum class KycOutcome { Approved, NeedsReview, Rejected }
enum class KycPhoto { DocumentFront, Selfie }

/** Where identity checks go. The real one is a Connect client over `proto/borderless/identity/v1`. */
interface KycRepository {
    suspend fun start(document: KycDocument): String
    suspend fun upload(sessionId: String, photo: KycPhoto, bytes: ByteArray)
    suspend fun submit(sessionId: String): KycOutcome

    /** The verification state the server holds, or null when this repository has none (the preview). */
    suspend fun status(): com.borderless.android.settings.VerificationStatus? = null
}

class KycFailure : Exception()

/** Simulated vendor: always approves. Never a real check. */
class PreviewKycRepository(private val outcome: KycOutcome = KycOutcome.Approved) : KycRepository {
    override suspend fun start(document: KycDocument): String { delay(400); return "preview-kyc" }
    override suspend fun upload(sessionId: String, photo: KycPhoto, bytes: ByteArray) { delay(500) }
    override suspend fun submit(sessionId: String): KycOutcome { delay(1_600); return outcome }
}

enum class VerifyStep { Intro, DocumentType, CaptureDocument, CaptureSelfie, Checking, Result }

data class VerifyState(
    val step: VerifyStep = VerifyStep.Intro,
    val document: KycDocument? = null,
    val sessionId: String? = null,
    val outcome: KycOutcome? = null,
    val loading: Boolean = false,
    val failed: Boolean = false,
) {
    /** What to record on the account once the sender leaves (iOS `resultingStatus`). */
    val resultingStatus: VerificationStatus? get() = when (outcome) {
        KycOutcome.Approved -> VerificationStatus.Verified
        KycOutcome.NeedsReview -> VerificationStatus.Pending
        else -> null
    }
}

/** Re-entering identity verification from Settings or Home (iOS `ReVerifyViewModel`). */
class VerifyModel(private val kyc: KycRepository, private val scope: CoroutineScope) {
    private val mutable = MutableStateFlow(VerifyState())
    val state: StateFlow<VerifyState> = mutable.asStateFlow()

    fun verifyNow() = mutable.update { if (it.step == VerifyStep.Intro) it.copy(step = VerifyStep.DocumentType, failed = false) else it }

    fun select(document: KycDocument) {
        val s = mutable.value
        if (s.step != VerifyStep.DocumentType || s.loading) return
        mutable.update { it.copy(document = document, loading = true) }
        scope.launch {
            try {
                val id = kyc.start(document)
                mutable.update { it.copy(loading = false, sessionId = id, step = VerifyStep.CaptureDocument) }
            } catch (e: CancellationException) { throw e } catch (_: Exception) {
                mutable.update { it.copy(loading = false, failed = true) }
            }
        }
    }

    fun photoCaptured(bytes: ByteArray) {
        val s = mutable.value
        val id = s.sessionId ?: return
        if (s.loading) return
        val photo = when (s.step) { VerifyStep.CaptureDocument -> KycPhoto.DocumentFront; VerifyStep.CaptureSelfie -> KycPhoto.Selfie; else -> return }
        mutable.update { it.copy(loading = true, failed = false) }
        scope.launch {
            try {
                kyc.upload(id, photo, bytes)
                if (photo == KycPhoto.DocumentFront) mutable.update { it.copy(loading = false, step = VerifyStep.CaptureSelfie) }
                else { mutable.update { it.copy(loading = false, step = VerifyStep.Checking) }; submit(id) }
            } catch (e: CancellationException) { throw e } catch (_: Exception) {
                mutable.update { it.copy(loading = false, failed = true) }
            }
        }
    }

    private fun submit(id: String) {
        scope.launch {
            try {
                val outcome = kyc.submit(id)
                mutable.update { it.copy(outcome = outcome, step = VerifyStep.Result) }
            } catch (e: CancellationException) { throw e } catch (_: Exception) {
                mutable.update { it.copy(outcome = null, failed = true, step = VerifyStep.Result) }
            }
        }
    }

    fun retry() {
        val s = mutable.value
        if (s.step != VerifyStep.Result) return
        if (s.outcome == null && s.sessionId != null) { mutable.update { it.copy(failed = false, step = VerifyStep.Checking) }; submit(s.sessionId); return }
        mutable.update { it.copy(failed = false, sessionId = null, outcome = null, step = VerifyStep.DocumentType) }
    }
}
