package com.borderless.android.identity

import com.borderless.identity.v1.AuthSession as ProtoAuthSession
import com.borderless.identity.v1.IdentityServiceClient
import com.borderless.identity.v1.deviceAttestation
import com.borderless.identity.v1.loginRequest
import com.borderless.identity.v1.pinCredential
import com.borderless.identity.v1.refreshTokenRequest
import com.borderless.identity.v1.requestOtpRequest
import com.borderless.identity.v1.setPinRequest
import com.borderless.identity.v1.verifyOtpRequest
import com.connectrpc.ProtocolClientConfig
import com.connectrpc.ResponseMessage
import com.connectrpc.extensions.GoogleJavaLiteProtobufStrategy
import com.connectrpc.impl.ProtocolClient
import com.connectrpc.okhttp.ConnectOkHttpClient
import com.connectrpc.protocols.NetworkProtocol
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.Dispatchers
import okhttp3.OkHttpClient

/** Production transport adapter for the generated identity Connect client. */
class ConnectIdentityClient(
    host: String,
    okHttpClient: OkHttpClient = secureHttpClient(),
) : IdentityClient {
    private val service: IdentityServiceClient

    init {
        require(host.startsWith("https://")) { "Identity endpoint must use HTTPS" }
        val protocol = ProtocolClient(
            ConnectOkHttpClient(okHttpClient),
            ProtocolClientConfig(
                host = host.trimEnd('/'),
                serializationStrategy = GoogleJavaLiteProtobufStrategy(),
                networkProtocol = NetworkProtocol.CONNECT,
                ioCoroutineContext = Dispatchers.IO,
            ),
        )
        service = IdentityServiceClient(protocol)
    }

    override suspend fun requestOtp(identifier: String): OtpRequest {
        val response = service.requestOtp(requestOtpRequest { this.identifier = identifier })
            .requireMessage()
        return OtpRequest(response.otpRequestId, response.resendAfterSeconds)
    }

    override suspend fun verifyOtp(requestId: String, code: String): OtpVerification {
        val response = service.verifyOtp(verifyOtpRequest {
            otpRequestId = requestId
            this.code = code
        }).requireMessage()
        return OtpVerification(response.isNewUser, response.preAuthToken)
    }

    override suspend fun setPin(
        preAuthToken: String,
        pin: String,
        preferredLanguage: Int,
        deviceAttestation: DeviceAttestation,
    ): AuthSession {
        val response = service.setPin(setPinRequest {
            this.preAuthToken = preAuthToken
            this.pin = pin
            preferredLanguageValue = preferredLanguage
            this.deviceAttestation = deviceAttestation {
                platform = deviceAttestation.platform
                attestationObject = com.google.protobuf.ByteString.copyFrom(deviceAttestation.attestationObject)
                publicKey = deviceAttestation.publicKeyBase64
            }
        }).requireMessage()
        return response.session.toDomain()
    }

    override suspend fun loginWithPin(preAuthToken: String, pin: String): AuthSession {
        val response = service.login(loginRequest {
            this.pin = pinCredential {
                this.preAuthToken = preAuthToken
                this.pin = pin
            }
        }).requireMessage()
        return response.session.toDomain()
    }

    override suspend fun refresh(refreshToken: String): AuthSession {
        val response = service.refreshToken(refreshTokenRequest {
            this.refreshToken = refreshToken
        }).requireMessage()
        return response.session.toDomain()
    }

    private fun ProtoAuthSession.toDomain() = AuthSession(
        userId = userId,
        accessToken = accessToken,
        refreshToken = refreshToken,
        accessTokenExpiresAtEpochMs = System.currentTimeMillis() +
            accessTokenExpiresInSeconds * 1_000L,
    )

    companion object {
        private fun secureHttpClient(): OkHttpClient = OkHttpClient.Builder()
            .connectTimeout(15, TimeUnit.SECONDS)
            .readTimeout(30, TimeUnit.SECONDS)
            .writeTimeout(15, TimeUnit.SECONDS)
            .build()
    }
}

private fun <T : Any> ResponseMessage<T>.requireMessage(): T {
    var message: T? = null
    var failure: Throwable? = null
    success { message = it.message }
    failure { failure = it.cause }
    failure?.let { throw IdentityTransportException(it) }
    return message ?: throw IdentityTransportException(
        IllegalStateException("Identity response contained no message"),
    )
}

class IdentityTransportException(cause: Throwable) : Exception("Identity request failed", cause)
