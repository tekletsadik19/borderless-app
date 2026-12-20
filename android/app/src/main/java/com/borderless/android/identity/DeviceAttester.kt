package com.borderless.android.identity

import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import java.security.KeyPair
import java.security.KeyPairGenerator
import java.security.MessageDigest
import java.security.Signature
import java.security.spec.ECGenParameterSpec
import java.util.Base64

/** Proves to identity-auth that this phone holds the key it registers (device binding). */
fun interface DeviceAttester {
    fun attest(): DeviceAttestation
}

/**
 * Development stand-in for Play Integrity, matching the backend's `SimulatedVerifier` for Android: an ECDSA P-256 key made in
 * the Android Keystore, its X.509 public key in base64, and an ECDSA signature over
 * `sha256("borderless-dev-attestation-v1:<platform>:<publicKeyB64>")`. It proves possession of a (hardware-backed where the
 * phone has it) key only. The real Play Integrity attester replaces it once the Google Cloud project is set up, and the
 * server refuses this one outside development.
 */
class SimulatedDeviceAttester(private val newKeyPair: () -> KeyPair = ::keystoreKeyPair) : DeviceAttester {
    override fun attest(): DeviceAttestation {
        val pair = newKeyPair()
        val publicKey = Base64.getEncoder().encodeToString(pair.public.encoded)
        val statement = MessageDigest.getInstance("SHA-256").digest("borderless-dev-attestation-v1:$PLATFORM:$publicKey".toByteArray())
        val signature = Signature.getInstance("SHA256withECDSA").apply { initSign(pair.private); update(statement) }.sign()
        return DeviceAttestation(PLATFORM, signature, publicKey)
    }

    companion object {
        const val PLATFORM = "ANDROID_PLAY_INTEGRITY"

        /** A fresh signing key held by the Keystore: the private half never leaves the device. */
        fun keystoreKeyPair(): KeyPair = KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_EC, "AndroidKeyStore").apply {
            initialize(
                KeyGenParameterSpec.Builder("borderless.device.${System.nanoTime()}", KeyProperties.PURPOSE_SIGN)
                    .setAlgorithmParameterSpec(ECGenParameterSpec("secp256r1"))
                    .setDigests(KeyProperties.DIGEST_SHA256)
                    .build(),
            )
        }.generateKeyPair()
    }
}
