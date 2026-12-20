package com.borderless.android.security

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import com.borderless.android.identity.AuthSession
import java.security.KeyStore
import java.util.Base64
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import org.json.JSONObject

/** Encrypted-at-rest storage for the rotating session token pair. */
class EncryptedSessionStore(context: Context) {
    private val preferences = context.applicationContext.getSharedPreferences(
        PREFERENCES_NAME,
        Context.MODE_PRIVATE,
    )

    fun save(session: AuthSession) {
        val json = JSONObject()
            .put("user_id", session.userId)
            .put("access_token", session.accessToken)
            .put("refresh_token", session.refreshToken)
            .put("access_token_expires_at", session.accessTokenExpiresAtEpochMs)
            .toString()
            .toByteArray(Charsets.UTF_8)

        // The Keystore insists on choosing the IV itself (a caller-supplied one is refused), so read it back from the cipher.
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.ENCRYPT_MODE, key())
        val nonce = cipher.iv
        val encrypted = cipher.doFinal(json)
        val packed = ByteArray(nonce.size + encrypted.size)
        nonce.copyInto(packed)
        encrypted.copyInto(packed, nonce.size)
        check(preferences.edit().putString(STORAGE_KEY, encode(packed)).commit()) {
            "Unable to persist the encrypted session"
        }
    }

    fun load(): AuthSession? {
        val encoded = preferences.getString(STORAGE_KEY, null) ?: return null
        return try {
            val packed = Base64.getDecoder().decode(encoded)
            require(packed.size > GCM_NONCE_BYTES) { "Malformed encrypted session" }
            val nonce = packed.copyOfRange(0, GCM_NONCE_BYTES)
            val encrypted = packed.copyOfRange(GCM_NONCE_BYTES, packed.size)
            val cipher = Cipher.getInstance(TRANSFORMATION)
            cipher.init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(GCM_TAG_BITS, nonce))
            val json = JSONObject(String(cipher.doFinal(encrypted), Charsets.UTF_8))
            AuthSession(
                userId = json.getString("user_id"),
                accessToken = json.getString("access_token"),
                refreshToken = json.getString("refresh_token"),
                accessTokenExpiresAtEpochMs = json.getLong("access_token_expires_at"),
            )
        } catch (_: Exception) {
            // A corrupted or undecryptable session must never be treated as
            // authenticated. Remove it and force a fresh sign-in.
            clear()
            null
        }
    }

    fun clear() {
        preferences.edit().remove(STORAGE_KEY).commit()
    }

    private fun key(): SecretKey {
        val store = KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }
        val existing = store.getKey(KEY_ALIAS, null)
        if (existing is SecretKey) return existing

        val generator = KeyGenerator.getInstance(
            KeyProperties.KEY_ALGORITHM_AES,
            ANDROID_KEYSTORE,
        )
        generator.init(
            KeyGenParameterSpec.Builder(
                KEY_ALIAS,
                KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT,
            )
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(256)
                .build(),
        )
        return generator.generateKey()
    }

    private fun encode(value: ByteArray): String = Base64.getEncoder().encodeToString(value)

    companion object {
        private const val ANDROID_KEYSTORE = "AndroidKeyStore"
        private const val KEY_ALIAS = "borderless.session.encryption.v1"
        private const val PREFERENCES_NAME = "borderless.session.v1"
        private const val STORAGE_KEY = "encrypted_session"
        private const val TRANSFORMATION = "AES/GCM/NoPadding"
        private const val GCM_NONCE_BYTES = 12
        private const val GCM_TAG_BITS = 128
    }
}
