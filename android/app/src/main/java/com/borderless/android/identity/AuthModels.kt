package com.borderless.android.identity

data class OtpRequest(
    val requestId: String,
    val resendAfterSeconds: Int,
)

data class OtpVerification(
    val isNewUser: Boolean,
    val preAuthToken: String,
)

data class AuthSession(
    val userId: String,
    val accessToken: String,
    val refreshToken: String,
    val accessTokenExpiresAtEpochMs: Long,
)

data class DeviceAttestation(
    val platform: String,
    val attestationObject: ByteArray,
    val publicKeyBase64: String,
)

interface IdentityClient {
    suspend fun requestOtp(identifier: String): OtpRequest

    suspend fun verifyOtp(requestId: String, code: String): OtpVerification

    suspend fun setPin(
        preAuthToken: String,
        pin: String,
        preferredLanguage: Int,
        deviceAttestation: DeviceAttestation,
    ): AuthSession

    suspend fun resetPin(preAuthToken: String, newPin: String): AuthSession

    suspend fun loginWithPin(preAuthToken: String, pin: String): AuthSession

    suspend fun refresh(refreshToken: String): AuthSession
}
