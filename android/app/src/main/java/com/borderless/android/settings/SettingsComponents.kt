package com.borderless.android.settings

import com.borderless.android.R
import androidx.compose.ui.res.stringResource
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.borderless.android.design.BRadius
import com.borderless.android.design.BSize
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BSwitch
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.Ph
import com.borderless.android.design.PhIcon
import com.borderless.android.design.PhWeight
import com.borderless.android.design.bType
import com.borderless.android.design.pressable
import androidx.compose.ui.semantics.contentDescription

/** A titled card of rows, the way Wise and Revolut group settings (iOS `SettingsGroup`). */
@Composable
fun SettingsGroup(title: String, content: @Composable () -> Unit) {
    val c = BTheme.colors
    Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
        Text(title, style = bType(BTypography.callout, FontWeight.SemiBold), color = c.textSecondary, modifier = Modifier.padding(start = BSpacing.xs).semantics { heading() })
        Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(c.surface)) { content() }
    }
}

/** Icon in a soft circle, the same for every row so the list scans quickly. */
@Composable
private fun RowIcon(icon: PhIcon, tint: Color) {
    Box(Modifier.size(36.dp).clip(CircleShape).background(BTheme.colors.background), contentAlignment = Alignment.Center) {
        Ph(icon, PhWeight.Regular, 20.dp, tint)
    }
}

@Composable
private fun RowDivider() = Box(Modifier.padding(start = 60.dp).fillMaxWidth().height(1.dp).background(BTheme.colors.separator))

/** A tappable row: icon, title, an optional value on the right, a chevron. */
@Composable
fun SettingsRow(
    icon: PhIcon, title: String, detail: String? = null, tint: Color = BTheme.colors.accent,
    isLast: Boolean = false, showsChevron: Boolean = true, onClick: () -> Unit,
) {
    val c = BTheme.colors
    Column {
        Row(
            Modifier.fillMaxWidth().heightIn(min = BSize.row).let { if (showsChevron) it.pressable(onClick) else it }
                .padding(horizontal = BSpacing.sm),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            RowIcon(icon, tint)
            Spacer(Modifier.width(BSpacing.sm))
            Text(title, style = bType(BTypography.body), color = c.textPrimary, modifier = Modifier.weight(1f))
            if (detail != null) Text(detail, style = bType(BTypography.callout), color = c.textSecondary, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(start = BSpacing.xs))
            if (showsChevron) { Spacer(Modifier.width(BSpacing.xs)); Ph(PhIcon.caretRight, PhWeight.Bold, 12.dp, c.textSecondary.copy(alpha = 0.6f)) }
        }
        if (!isLast) RowDivider()
    }
}

/** A row with a switch. The subtitle says what turning it on does. */
@Composable
fun SettingsToggleRow(
    icon: PhIcon, title: String, isOn: Boolean, onChange: (Boolean) -> Unit,
    subtitle: String? = null, tint: Color = BTheme.colors.accent, isLast: Boolean = false,
) {
    val c = BTheme.colors
    Column {
        Row(
            Modifier.fillMaxWidth().heightIn(min = BSize.row).padding(horizontal = BSpacing.sm, vertical = BSpacing.xs),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            RowIcon(icon, tint)
            Spacer(Modifier.width(BSpacing.sm))
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(title, style = bType(BTypography.body), color = c.textPrimary)
                if (subtitle != null) Text(subtitle, style = bType(BTypography.caption), color = c.textSecondary)
            }
            Spacer(Modifier.width(BSpacing.sm))
            BSwitch(isOn, onChange, title)
        }
        if (!isLast) RowDivider()
    }
}

enum class VerificationStatus { NotStarted, Pending, Verified }

/** Who is signed in, and whether they can send yet (iOS `ProfileHeader`). */
@Composable
fun ProfileHeader(name: String, phone: String?, verification: VerificationStatus, onVerify: () -> Unit) {
    val c = BTheme.colors
    val initials = name.split(' ').filter { it.isNotEmpty() }.take(2).map { it.first() }.joinToString("").uppercase()
    Column(verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
        Row(
            Modifier.semantics(mergeDescendants = true) { contentDescription = listOfNotNull(name, phone).joinToString(", ") },
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm),
        ) {
            Box(Modifier.size(64.dp).clip(CircleShape).background(c.ink), contentAlignment = Alignment.Center) {
                if (initials.isNotEmpty()) Text(initials, style = bType(BTypography.title), color = c.onInk) else Ph(PhIcon.user, PhWeight.Fill, 28.dp, c.onInk)
            }
            Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xxs)) {
                Text(name, style = bType(BTypography.title), color = c.textPrimary, maxLines = 1, overflow = TextOverflow.Ellipsis)
                if (phone != null) Text(phone, style = bType(BTypography.callout), color = c.textSecondary)
            }
        }
        val (icon, fill, title, detail, tint) = when (verification) {
            VerificationStatus.Verified -> Status(PhIcon.shieldCheck, true, stringResource(R.string.identity_verified), stringResource(R.string.you_re_all_set_to_send), c.success)
            VerificationStatus.Pending -> Status(PhIcon.clock, true, stringResource(R.string.verification_in_review), stringResource(R.string.usually_up_to_a_day_we_ll_notify_you), c.textPrimary)
            VerificationStatus.NotStarted -> Status(PhIcon.identificationCard, false, stringResource(R.string.verify_your_identity), stringResource(R.string.needed_before_your_first_transfer), c.ink)
        }
        Row(
            Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(c.surface).pressable(onVerify).padding(BSpacing.sm),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm),
        ) {
            Box(Modifier.width(36.dp), contentAlignment = Alignment.Center) { Ph(icon, if (fill) PhWeight.Fill else PhWeight.Regular, 22.dp, tint) }
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(title, style = bType(BTypography.headline), color = c.textPrimary)
                Text(detail, style = bType(BTypography.caption), color = c.textSecondary)
            }
            Ph(PhIcon.caretRight, PhWeight.Bold, 12.dp, c.textSecondary)
        }
    }
}

private data class Status(val icon: PhIcon, val fill: Boolean, val title: String, val detail: String, val tint: Color)
