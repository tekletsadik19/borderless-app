package com.borderless.android.savings

import androidx.compose.foundation.background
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
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.borderless.android.R
import com.borderless.android.design.BGradient
import com.borderless.android.design.BRadius
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.Ph
import com.borderless.android.design.PhIcon
import com.borderless.android.design.PhWeight
import com.borderless.android.design.bType
import com.borderless.android.design.pressable

/** The icon every Home card leads with: a tinted rounded square (iOS `HomeChip`). */
@Composable
fun HomeChip(icon: PhIcon, tint: Color, weight: PhWeight = PhWeight.Regular) {
    Box(Modifier.size(44.dp).clip(RoundedCornerShape(12.dp)).background(tint.copy(alpha = 0.14f)), contentAlignment = Alignment.Center) { Ph(icon, weight, 22.dp, tint) }
}

/**
 * Savings on Home, in one of two places and never both (iOS `SavingsHomeCard`):
 * [SavingsHomeCard] at the top once money is saved, [SavingsInvitation] as a quiet line at the very end otherwise.
 * Always at today's rate and never a promise; amounts hide with the wallet's balances.
 */
@Composable
fun SavingsHomeCard(overview: SavingsOverview?, hidden: Boolean, onOpen: () -> Unit, onAdd: () -> Unit) {
    if (overview == null || overview.balance.minorUnits <= 0) return
    val c = BTheme.colors
    val locale = LocalConfiguration.current.locales[0]
    Row(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.lg)).background(c.surface).padding(BSpacing.md),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm),
    ) {
        Row(Modifier.weight(1f).pressable(onOpen, Role.Button).semantics(mergeDescendants = true) {}, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
            HomeChip(PhIcon.piggyBank, c.accent)
            Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xxs)) {
                Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs), verticalAlignment = Alignment.CenterVertically) {
                    Text(stringResource(R.string.savings), style = bType(BTypography.headline), color = c.textPrimary)
                    if (overview.rateAvailable) Text(
                        stringResource(R.string.a_year, overview.ratePercent(locale)), style = bType(BTypography.caption, FontWeight.SemiBold), color = c.accent,
                        modifier = Modifier.clip(CircleShape).background(c.accent.copy(alpha = 0.12f)).padding(horizontal = BSpacing.xs, vertical = 3.dp),
                    )
                }
                Text(if (hidden) "••••" else overview.balance.formatted(locale), style = bType(BTypography.title).copy(fontFeatureSettings = "tnum"), color = c.textPrimary, maxLines = 1)
                if (!hidden && overview.earnedThisMonth.minorUnits > 0) Text(
                    stringResource(R.string.this_month_2, overview.earnedThisMonth.formatted(locale)),
                    style = bType(BTypography.caption).copy(fontFeatureSettings = "tnum"), color = c.success,
                )
            }
        }
        Box(
            Modifier.size(44.dp).clip(CircleShape).background(BGradient.accent(c)).pressable(onAdd, Role.Button),
            contentAlignment = Alignment.Center,
        ) { Ph(PhIcon.plus, PhWeight.Bold, 18.dp, c.onAccent, stringResource(R.string.add_to_savings)) }
    }
}

@Composable
fun SavingsInvitation(overview: SavingsOverview?, onOpen: () -> Unit, onDismiss: () -> Unit) {
    if (overview == null || overview.balance.minorUnits > 0) return
    val c = BTheme.colors
    Box(Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.lg)).background(c.surface)) {
        Row(
            Modifier.fillMaxWidth().pressable(onOpen, Role.Button).padding(BSpacing.md).padding(end = BSpacing.md),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm),
        ) {
            HomeChip(PhIcon.piggyBank, c.accent)
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(BSpacing.xxs)) {
                Text(stringResource(R.string.put_idle_money_to_work), style = bType(BTypography.headline), color = c.textPrimary)
                Text(stringResource(R.string.earn_a_variable_rate_while_it_waits_take), style = bType(BTypography.callout), color = c.textSecondary)
            }
        }
        Box(Modifier.align(Alignment.TopEnd).size(44.dp).pressable(onDismiss, Role.Button), contentAlignment = Alignment.Center) {
            Ph(PhIcon.x, PhWeight.Bold, 12.dp, c.textSecondary, stringResource(R.string.dismiss))
        }
    }
}
