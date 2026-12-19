package com.borderless.android.security

import android.os.Build
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyInfo
import android.security.keystore.KeyProperties
import java.security.KeyFactory
import java.security.KeyPairGenerator
import java.security.KeyStore
import java.security.PublicKey
import java.security.Signature
import java.security.spec.ECGenParameterSpec
import java.util.Base64

/**
 * Owns the non-exportable key used to identify this app installation.
 *
 * The private key never leaves Android Keystore. The backend must register the
 * public key and verify signatures over a canonical request envelope. This
 * class intentionally does not store tokens, PINs, or server credentials.
 */
class DeviceKeyStore {

    /** Standard Base64 encoding expected by the identity proto. */
    fun publicKeyBase64(): String =
        Base64.getEncoder().encodeToString(publicKey().encoded)

    /** Signs a canonical, non-secret request envelope with SHA-256/ECDSA. */
    fun sign(payload: ByteArray): ByteArray {
        require(payload.isNotEmpty()) { "Cannot sign an empty request envelope" }
        val signature = Signature.getInstance(SIGNATURE_ALGORITHM)
        signature.initSign(privateKey())
        signature.update(payload)
        return signature.sign()
    }

    /**
     * Development-only proof used by the repository's simulated verifier.
     * Production must replace this with the Play Integrity enrollment flow.
     */
    fun developmentAttestationObject(): ByteArray {
        val statement = "borderless-dev-attestation-v1:ANDROID_PLAY_INTEGRITY:${publicKeyBase64()}"
            .toByteArray(Charsets.UTF_8)
        return sign(statement)
    }

    fun delete() {
        keyStore().deleteEntry(KEY_ALIAS)
    }

    /** True when the key is hardware-backed; treat false as a risk signal. */
    fun isHardwareBacked(): Boolean {
        val privateKey = privateKey()
        val factory = KeyFactory.getInstance(privateKey.algorithm, ANDROID_KEYSTORE)
        val keyInfo = factory.getKeySpec(privateKey, KeyInfo::class.java) as KeyInfo
        return keyInfo.isInsideSecureHardware
    }

    private fun publicKey(): PublicKey = keyPair().public

    private fun privateKey() = keyPair().private

    private fun keyPair() = keyStore().let { store ->
        if (!store.containsAlias(KEY_ALIAS)) generateKeyPair()
        val entry = store.getEntry(KEY_ALIAS, null) as? KeyStore.PrivateKeyEntry
            ?: error("Keystore entry is not a private key")
        java.security.KeyPair(entry.certificate.publicKey, entry.privateKey)
    }

    private fun generateKeyPair(): java.security.KeyPair {
        val generator = KeyPairGenerator.getInstance(
            KeyProperties.KEY_ALGORITHM_EC,
            ANDROID_KEYSTORE,
        )
        val baseSpec = KeyGenParameterSpec.Builder(
            KEY_ALIAS,
            KeyProperties.PURPOSE_SIGN,
        )
            .setAlgorithmParameterSpec(ECGenParameterSpec(EC_CURVE))
            .setDigests(KeyProperties.DIGEST_SHA256)

        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            try {
                baseSpec.setIsStrongBoxBacked(true)
                generator.initialize(baseSpec.build())
                return generator.generateKeyPair()
            } catch (_: Exception) {
                // StrongBox is optional. Fall back to the device Keystore and
                // expose hardware-backed status to the risk engine.
            }
        }

        generator.initialize(baseSpec.build())
        return generator.generateKeyPair()
    }

    private fun keyStore(): KeyStore = KeyStore.getInstance(ANDROID_KEYSTORE).apply {
        load(null)
    }

    companion object {
        private const val ANDROID_KEYSTORE = "AndroidKeyStore"
        private const val KEY_ALIAS = "borderless.device.signing.v1"
        private const val SIGNATURE_ALGORITHM = "SHA256withECDSA"
        private const val EC_CURVE = "secp256r1"
    }
}
