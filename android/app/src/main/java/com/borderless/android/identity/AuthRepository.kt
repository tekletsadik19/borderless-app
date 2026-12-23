package com.borderless.android.identity

import com.borderless.android.security.EncryptedSessionStore

/**
 * Coordinates identity calls and the encrypted session boundary.
 *
 * Pre-auth tokens are deliberately kept only in the caller's memory. Session
 * tokens are persisted only after a successful server response.
 */
class AuthRepository(
    private val identityClient: IdentityClient,
    private val sessionStore: EncryptedSessionStore,
) {
    suspend fun requestOtp(identifier: String): OtpRequest {
        require(identifier.isNotBlank()) { "Identifier cannot be empty" }
        return identityClient.requestOtp(identifier.trim())
    }

    suspend fun verifyOtp(requestId: String, code: String): OtpVerification {
        require(requestId.isNotBlank()) { "OTP request ID cannot be empty" }
        require(code.length in 4..8) { "OTP code has an invalid length" }
        return identityClient.verifyOtp(requestId, code)
    }

    suspend fun completeSignup(
        verification: OtpVerification,
        pin: String,
        preferredLanguage: Int,
        deviceAttestation: DeviceAttestation,
    ): AuthSession {
        check(verification.isNewUser) { "Signup requires a new-user verification" }
        val session = identityClient.setPin(
            preAuthToken = verification.preAuthToken,
            pin = pin,
            preferredLanguage = preferredLanguage,
            deviceAttestation = deviceAttestation,
        )
        sessionStore.save(session)
        return session
    }

    suspend fun login(
        verification: OtpVerification,
        pin: String,
    ): AuthSession {
        check(!verification.isNewUser) { "Login requires an existing-user verification" }
        val session = identityClient.loginWithPin(verification.preAuthToken, pin)
        sessionStore.save(session)
        return session
    }

    suspend fun resetPin(verification: OtpVerification, newPin: String): AuthSession {
        check(!verification.isNewUser) { "Reset requires an existing-user verification" }
        return identityClient.resetPin(verification.preAuthToken, newPin).also(sessionStore::save)
    }

    suspend fun refresh(): AuthSession? {
        val current = sessionStore.load() ?: return null
        return try {
            identityClient.refresh(current.refreshToken).also(sessionStore::save)
        } catch (e: IdentityException) {
            // The server refusing the token ends the session. Being offline does not: the session is kept for next time.
            if (e.failure == IdentityFailure.InvalidCode) { sessionStore.clear(); null } else throw e
        } catch (_: SessionRefreshRejected) {
            sessionStore.clear()
            null
        }
    }

    fun currentSession(): AuthSession? = sessionStore.load()

    /** An access token good for at least a minute: the saved one, or a fresh one from the refresh token (iOS `validAccessToken`). */
    suspend fun validAccessToken(): String {
        val current = sessionStore.load() ?: throw IdentityException(IdentityFailure.WrongPin)
        if (current.accessTokenExpiresAtEpochMs - System.currentTimeMillis() > 60_000) return current.accessToken
        return (refresh() ?: throw IdentityException(IdentityFailure.WrongPin)).accessToken
    }

    fun logout() = sessionStore.clear()
}

class SessionRefreshRejected : Exception()
