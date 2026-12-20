package com.borderless.android.settings

import androidx.compose.foundation.background
import com.borderless.android.R
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.borderless.android.design.BDialog
import com.borderless.android.design.BPage
import com.borderless.android.design.BRadius
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.Ph
import com.borderless.android.design.PhIcon
import com.borderless.android.design.PhWeight
import com.borderless.android.design.bType
import com.borderless.android.design.pressable
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

/** One phone signed in to the account (iOS `SecurityDevice`). */
data class TrustedDevice(val id: String, val name: String, val isCurrent: Boolean, val lastUsedMs: Long)

/** The account's signed-in devices. The real implementation is the `AccountSecurity` Connect client. */
interface TrustedDevicesRepository {
    suspend fun devices(): List<TrustedDevice>
    suspend fun remove(id: String)
}

/** A believable account for preview builds: this phone first, then two others. Removing really removes. */
class PreviewTrustedDevicesRepository(thisPhone: String, now: () -> Long = System::currentTimeMillis) : TrustedDevicesRepository {
    private val day = 24L * 60 * 60 * 1000
    private val all = mutableListOf(
        TrustedDevice("this", thisPhone, true, now()),
        TrustedDevice("d2", "Google Pixel 8", false, now() - day),
        TrustedDevice("d3", "Samsung Galaxy A54", false, now() - 12 * day),
    )
    override suspend fun devices(): List<TrustedDevice> = all.sortedByDescending { it.isCurrent }.toList()
    override suspend fun remove(id: String) { all.removeAll { it.id == id && !it.isCurrent } }
}

data class TrustedDevicesState(val devices: List<TrustedDevice> = emptyList(), val loading: Boolean = true, val failed: Boolean = false)

class TrustedDevicesModel(private val repo: TrustedDevicesRepository, private val scope: CoroutineScope) {
    private val mutable = MutableStateFlow(TrustedDevicesState())
    val state: StateFlow<TrustedDevicesState> = mutable.asStateFlow()

    fun load() { scope.launch { refresh() } }

    fun remove(device: TrustedDevice) {
        // The phone you are holding cannot remove itself; that is signing out.
        if (device.isCurrent) return
        scope.launch {
            try { repo.remove(device.id); refresh() } catch (_: Exception) { mutable.value = mutable.value.copy(failed = true) }
        }
    }

    private suspend fun refresh() {
        mutable.value = try { TrustedDevicesState(repo.devices(), loading = false) } catch (_: Exception) { mutable.value.copy(loading = false, failed = true) }
    }
}

/** Trusted devices (#22): every phone signed in to the account, when it was last used, and a way to sign one out at once. */
@Composable
fun TrustedDevicesPage(repo: TrustedDevicesRepository, onDismiss: () -> Unit) {
    val c = BTheme.colors
    val scope = rememberCoroutineScope()
    val model = remember { TrustedDevicesModel(repo, scope).also { it.load() } }
    val s by model.state.collectAsState()
    var removing by remember { mutableStateOf<TrustedDevice?>(null) }
    BPage(onDismiss, title = stringResource(R.string.trusted_devices)) {
        Column(verticalArrangement = Arrangement.spacedBy(BSpacing.md)) {
            Text(stringResource(R.string.these_devices_can_open_your_account_if_y), style = bType(BTypography.callout), color = c.textSecondary)
            if (s.failed) Text(stringResource(R.string.we_couldn_t_reach_the_server_try_again_i), style = bType(BTypography.callout), color = c.danger)
            s.devices.forEach { DeviceRow(it) { removing = it } }
            Text(stringResource(R.string.we_alert_you_when_a_new_device_signs_in), style = bType(BTypography.caption), color = c.textSecondary)
        }
    }
    removing?.let { device ->
        BDialog(
            stringResource(R.string.remove_this_device), stringResource(R.string.it_is_signed_out_immediately_to_use_it_a), stringResource(R.string.remove_device),
            onDismiss = { removing = null }, destructive = true, dismissLabel = stringResource(R.string.keep_it),
        ) { removing = null; model.remove(device) }
    }
}

@Composable
private fun DeviceRow(device: TrustedDevice, onRemove: () -> Unit) {
    val c = BTheme.colors
    val lastUsed = remember(device.lastUsedMs) {
        android.text.format.DateUtils.getRelativeTimeSpanString(device.lastUsedMs, System.currentTimeMillis(), android.text.format.DateUtils.DAY_IN_MILLIS).toString()
    }
    Row(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.lg)).background(c.surface).padding(BSpacing.md).semantics(mergeDescendants = true) {},
        horizontalArrangement = Arrangement.spacedBy(BSpacing.sm), verticalAlignment = Alignment.CenterVertically,
    ) {
        val tint = if (device.isCurrent) c.success else c.accent
        Box(Modifier.size(44.dp).clip(CircleShape).background(c.background), contentAlignment = Alignment.Center) {
            Ph(if (device.isCurrent) PhIcon.shieldCheck else PhIcon.lock, PhWeight.Fill, 22.dp, tint)
        }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(BSpacing.xxs)) {
            Text(device.name, style = bType(BTypography.headline), color = c.textPrimary)
            Text(if (device.isCurrent) stringResource(R.string.using_now) else stringResource(R.string.last_used, lastUsed), style = bType(BTypography.callout), color = c.textSecondary)
        }
        if (device.isCurrent) Text(stringResource(R.string.this_device), style = bType(BTypography.caption, FontWeight.SemiBold), color = c.success)
        else Box(Modifier.heightIn(min = 44.dp).pressable(onRemove, Role.Button), contentAlignment = Alignment.Center) {
            Text(stringResource(R.string.remove), style = bType(BTypography.callout, FontWeight.SemiBold), color = c.danger)
        }
    }
}
