package com.borderless.android.profile

import com.borderless.android.net.ApiException
import com.borderless.android.net.bearer
import com.borderless.android.net.connectClient
import com.borderless.android.net.orThrow
import com.borderless.android.settings.VerificationStatus
import com.borderless.kyc.v1.DocumentType
import com.borderless.kyc.v1.KycServiceClient
import com.borderless.kyc.v1.PhotoKind
import com.borderless.kyc.v1.VerificationState
import com.borderless.kyc.v1.applicant
import com.borderless.kyc.v1.getVerificationStatusRequest
import com.borderless.kyc.v1.startVerificationRequest
import com.borderless.kyc.v1.submitVerificationRequest
import com.borderless.kyc.v1.uploadDocumentRequest
import com.google.protobuf.ByteString

/**
 * The real `kyc.v1.KycService` (iOS `RealKycClient`). A real vendor reviews asynchronously, so a submit often reads
 * "we're checking"; the decision shows through [status] later. Only this person's verification is ever touched.
 */
class ConnectKycClient(
    host: String,
    private val token: suspend () -> String,
    private val applicant: () -> StoredDetails?,
) : KycRepository {
    private val api = KycServiceClient(connectClient(host))

    override suspend fun start(document: KycDocument): String {
        val a = applicant() ?: throw KycFailure()
        return call {
            api.startVerification(startVerificationRequest {
                documentType = when (document) {
                    KycDocument.Passport -> DocumentType.DOCUMENT_TYPE_PASSPORT
                    KycDocument.IdCard -> DocumentType.DOCUMENT_TYPE_ID_CARD
                    KycDocument.ResidencePermit -> DocumentType.DOCUMENT_TYPE_RESIDENCE_PERMIT
                }
                applicant = applicant {
                    firstName = a.firstName; lastName = a.lastName
                    birthYear = a.birthYear; birthMonth = a.birthMonth; birthDay = a.birthDay; countryCode = a.countryCode
                }
            }, bearer(token)).orThrow().verificationId
        }
    }

    override suspend fun upload(sessionId: String, photo: KycPhoto, bytes: ByteArray) {
        call {
            api.uploadDocument(uploadDocumentRequest {
                verificationId = sessionId
                this.photo = if (photo == KycPhoto.Selfie) PhotoKind.PHOTO_KIND_SELFIE else PhotoKind.PHOTO_KIND_DOCUMENT_FRONT
                jpeg = ByteString.copyFrom(bytes)
            }, bearer(token)).orThrow()
        }
    }

    override suspend fun submit(sessionId: String): KycOutcome = call {
        when (api.submitVerification(submitVerificationRequest { verificationId = sessionId }, bearer(token)).orThrow().status.state) {
            VerificationState.VERIFICATION_STATE_VERIFIED -> KycOutcome.Approved
            VerificationState.VERIFICATION_STATE_RETRY_REQUIRED, VerificationState.VERIFICATION_STATE_REJECTED -> KycOutcome.Rejected
            else -> KycOutcome.NeedsReview
        }
    }

    override suspend fun status(): VerificationStatus? = call {
        when (api.getVerificationStatus(getVerificationStatusRequest { }, bearer(token)).orThrow().status.state) {
            VerificationState.VERIFICATION_STATE_VERIFIED -> VerificationStatus.Verified
            VerificationState.VERIFICATION_STATE_PENDING, VerificationState.VERIFICATION_STATE_MANUAL_REVIEW -> VerificationStatus.Pending
            else -> VerificationStatus.NotStarted
        }
    }

    private suspend fun <T> call(block: suspend () -> T): T = try { block() } catch (e: ApiException) { throw KycFailure() }
}
