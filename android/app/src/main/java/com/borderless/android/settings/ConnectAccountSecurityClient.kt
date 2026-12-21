package com.borderless.android.settings

import com.borderless.android.net.ApiException
import com.borderless.android.net.bearer
import com.borderless.android.net.connectClient
import com.borderless.android.net.orThrow
import com.borderless.identity.v1.ChangePinStatus
import com.borderless.identity.v1.IdentityServiceClient
import com.borderless.identity.v1.changePinRequest
import com.borderless.identity.v1.listDevicesRequest
import com.borderless.identity.v1.revokeDeviceRequest
import java.time.Instant

/** The identity service's change-PIN and device calls, for Settings > Change passcode and Trusted devices. */
class ConnectAccountSecurityClient(host: String, private val token: suspend () -> String) : PasscodeRepository, TrustedDevicesRepository {
    private val api = IdentityServiceClient(connectClient(host))

    override suspend fun change(current: String, new: String): PasscodeResult {
        val r = try { api.changePin(changePinRequest { currentPin = current; newPin = new }, bearer(token)).orThrow() } catch (e: ApiException) { return PasscodeResult.Network }
        return when (r.status) {
            ChangePinStatus.CHANGE_PIN_STATUS_CHANGED -> PasscodeResult.Changed
            ChangePinStatus.CHANGE_PIN_STATUS_WRONG_CURRENT_PIN -> PasscodeResult.WrongCurrent(r.attemptsLeft)
            ChangePinStatus.CHANGE_PIN_STATUS_LOCKED -> PasscodeResult.LockedOut((r.retryAfterSeconds + 59) / 60)
            ChangePinStatus.CHANGE_PIN_STATUS_WEAK_NEW_PIN -> PasscodeResult.WeakNew
            ChangePinStatus.CHANGE_PIN_STATUS_SAME_AS_CURRENT -> PasscodeResult.SameAsCurrent
            else -> PasscodeResult.Network
        }
    }

    override suspend fun devices(): List<TrustedDevice> =
        api.listDevices(listDevicesRequest { }, bearer(token)).orThrow().devicesList.map {
            TrustedDevice(
                it.deviceId, it.displayName.ifBlank { friendly(it.platform) }, it.isCurrentDevice,
                runCatching { Instant.parse(it.lastSeenAt).toEpochMilli() }.getOrDefault(0L),
            )
        }.sortedByDescending { it.isCurrent }

    override suspend fun remove(id: String) { api.revokeDevice(revokeDeviceRequest { deviceId = id }, bearer(token)).orThrow() }

    /** The service names a device by its attestation platform; people know it as a kind of phone. */
    private fun friendly(platform: String) = when {
        platform.startsWith("ANDROID", ignoreCase = true) -> "Android phone"
        platform.startsWith("IOS", ignoreCase = true) || platform.startsWith("APPLE", ignoreCase = true) -> "iPhone"
        else -> platform.lowercase().replace('_', ' ').replaceFirstChar { it.uppercase() }
    }
}
