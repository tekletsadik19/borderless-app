package com.borderless.android.settings

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.borderless.android.R
import com.borderless.android.design.BPage
import com.borderless.android.design.BRadius
import com.borderless.android.design.BSize
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.ButtonStyle
import com.borderless.android.design.Ph
import com.borderless.android.design.PhIcon
import com.borderless.android.design.PhWeight
import com.borderless.android.design.PrimaryButton
import com.borderless.android.design.bType

/** Premium: fee-free sends, better rates, priority support (iOS `MembershipView`). */
@Composable
fun PremiumPage(isPremium: Boolean, onChange: (Boolean) -> Unit, onDismiss: () -> Unit) {
    val c = BTheme.colors
    BPage(onDismiss, title = null) {
        Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            Ph(PhIcon.star, PhWeight.Fill, 40.dp, c.gold)
            Text(stringResource(if (isPremium) R.string.you_re_on_premium else R.string.go_premium), style = bType(BTypography.largeTitle), color = c.textPrimary)
            Text(
                stringResource(if (isPremium) R.string.every_transfer_fee_is_waived_while_your else R.string.fee_free_transfers_better_rates_and_prio),
                style = bType(BTypography.body), color = c.textSecondary,
            )
        }
        Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(c.surface)) {
            Benefit(PhIcon.paperPlaneTilt, stringResource(R.string.fee_free_transfers), stringResource(R.string.no_transfer_fee_on_any_send_any_amount), false)
            Benefit(PhIcon.globe, stringResource(R.string.better_rates), stringResource(R.string.the_fee_waiver_means_more_of_what_you_se), false)
            Benefit(PhIcon.users, stringResource(R.string.priority_support), stringResource(R.string.your_messages_route_to_the_front_of_the), true)
        }
        if (isPremium) PrimaryButton(stringResource(R.string.cancel_premium), style = ButtonStyle.Secondary) { onChange(false) }
        else PrimaryButton(stringResource(R.string.upgrade_to_premium)) { onChange(true) }
    }
}

@Composable
private fun Benefit(icon: PhIcon, title: String, detail: String, isLast: Boolean) {
    val c = BTheme.colors
    Column {
        Row(
            Modifier.fillMaxWidth().heightIn(min = BSize.row).padding(BSpacing.sm).semantics(mergeDescendants = true) {},
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm),
        ) {
            Box(Modifier.width(32.dp), contentAlignment = Alignment.Center) { Ph(icon, PhWeight.Fill, 20.dp, c.accent) }
            Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(title, style = bType(BTypography.headline), color = c.textPrimary)
                Text(detail, style = bType(BTypography.caption), color = c.textSecondary)
            }
        }
        if (!isLast) Box(Modifier.fillMaxWidth().height(1.dp).background(c.separator))
    }
}
