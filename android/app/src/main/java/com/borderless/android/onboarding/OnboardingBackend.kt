package com.borderless.android.onboarding

import com.borderless.android.identity.AuthRepository
import com.borderless.android.identity.AuthSession
import com.borderless.android.identity.DeviceAttester
import com.borderless.android.identity.OtpRequest
import com.borderless.android.identity.OtpVerification

/**
 * What the sign-in flow asks of the server (iOS `IdentityClient` as the onboarding view model uses it). Calls throw
 * [com.borderless.android.identity.IdentityException] carrying what went wrong. Without one the flow runs as a preview.
 */
interface OnboardingBackend {
    suspend fun requestOtp(e164: String): OtpRequest
    suspend fun verifyOtp(requestId: String, code: String): OtpVerification
    suspend fun createAccount(verification: OtpVerification, pin: String): AuthSession
    suspend fun logIn(verification: OtpVerification, pin: String): AuthSession
    suspend fun resetPin(verification: OtpVerification, pin: String): AuthSession
}

class RealOnboardingBackend(
    private val auth: AuthRepository,
    private val attester: DeviceAttester,
    private val language: () -> Int,
) : OnboardingBackend {
    override suspend fun requestOtp(e164: String) = auth.requestOtp(e164)
    override suspend fun verifyOtp(requestId: String, code: String) = auth.verifyOtp(requestId, code)
    override suspend fun createAccount(verification: OtpVerification, pin: String) = auth.completeSignup(verification, pin, language(), attester.attest())
    override suspend fun logIn(verification: OtpVerification, pin: String) = auth.login(verification, pin)
    override suspend fun resetPin(verification: OtpVerification, pin: String) = auth.resetPin(verification, pin)
}
