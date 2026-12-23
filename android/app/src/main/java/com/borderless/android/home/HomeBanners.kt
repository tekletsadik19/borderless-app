package com.borderless.android.home

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.borderless.android.R
import com.borderless.android.design.BRadius
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.Ph
import com.borderless.android.design.PhIcon
import com.borderless.android.design.PhWeight
import com.borderless.android.design.bType
import com.borderless.android.design.pressable
import com.borderless.android.savings.HomeChip
import java.time.LocalDate
import java.time.temporal.ChronoUnit

/** A diaspora holiday worth a nudge to send something home (iOS `HomeCampaign`). */
data class HomeCampaign(val id: String, val holiday: Holiday, val date: LocalDate) {
    enum class Holiday { Meskel, Genna, Fasika, Enkutatash }

    companion object {
        /** Days before the holiday the banner starts showing. */
        const val LEAD = 10

        /** Data, not logic: extend the table each year. Same dates as iOS. */
        private val table = listOf(
            HomeCampaign("meskel-2026", Holiday.Meskel, LocalDate.of(2026, 9, 27)),
            HomeCampaign("genna-2027", Holiday.Genna, LocalDate.of(2027, 1, 7)),
            HomeCampaign("fasika-2027", Holiday.Fasika, LocalDate.of(2027, 5, 2)),
            HomeCampaign("enkutatash-2027", Holiday.Enkutatash, LocalDate.of(2027, 9, 12)),
        )

        fun upcoming(today: LocalDate = LocalDate.now()): HomeCampaign? =
            table.firstOrNull { ChronoUnit.DAYS.between(today, it.date) in 0..LEAD.toLong() }
    }
}

/**
 * At most one promotion is ever on screen, and only when nothing needs the sender's attention
 * (iOS `HomeBanner.next`). Verification is handled by the blocking card, not here.
 */
sealed interface HomePromo {
    val id: String
    data class Campaign(val campaign: HomeCampaign) : HomePromo { override val id get() = campaign.id }
    data object Invite : HomePromo { override val id get() = "invite" }

    companion object {
        fun next(verified: Boolean, campaign: HomeCampaign?, dismissed: Set<String>): HomePromo? {
            if (!verified) return null
            if (campaign != null && campaign.id !in dismissed) return Campaign(campaign)
            return if ("invite" !in dismissed) Invite else null
        }
    }
}

/** The transfer a sender opens the app to check: the newest one still in progress. */
fun liveTransfer(transfers: List<TransferItem>): TransferItem? =
    transfers.filter { it.tone == TransferTone.Progress }.maxByOrNull { it.createdAt }

/** Quiet tap-anywhere row you can dismiss (iOS `HomeBannerView.promo`). */
@Composable
fun HomePromoCard(promo: HomePromo, onOpen: () -> Unit, onDismiss: () -> Unit) {
    val c = BTheme.colors
    val (icon, weight, tint) = when (promo) {
        is HomePromo.Campaign -> Triple(PhIcon.star, PhWeight.Fill, c.gold)
        HomePromo.Invite -> Triple(PhIcon.users, PhWeight.Regular, c.accent)
    }
    val title = when (promo) {
        is HomePromo.Campaign -> when (promo.campaign.holiday) {
            HomeCampaign.Holiday.Meskel -> stringResource(R.string.meskel_is_coming)
            HomeCampaign.Holiday.Genna -> stringResource(R.string.genna_is_coming)
            HomeCampaign.Holiday.Fasika -> stringResource(R.string.fasika_is_coming)
            HomeCampaign.Holiday.Enkutatash -> stringResource(R.string.enkutatash_is_coming)
        }
        HomePromo.Invite -> stringResource(R.string.bring_your_family_along)
    }
    val message = when (promo) {
        is HomePromo.Campaign -> stringResource(R.string.send_something_home_in_time_you_ll_see_t)
        HomePromo.Invite -> stringResource(R.string.invite_family_and_friends_to_send_home_t)
    }
    Box(Modifier.fillMaxWidth()) {
        Row(
            Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.lg)).background(c.surface).pressable(onOpen)
                .padding(BSpacing.md).padding(end = BSpacing.md),
            horizontalArrangement = Arrangement.spacedBy(BSpacing.sm), verticalAlignment = Alignment.CenterVertically,
        ) {
            HomeChip(icon, tint, weight)
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(BSpacing.xxs)) {
                Text(title, style = bType(BTypography.headline), color = c.textPrimary)
                Text(message, style = bType(BTypography.callout), color = c.textSecondary)
            }
        }
        Box(
            Modifier.align(Alignment.TopEnd).size(44.dp).pressable(onDismiss),
            contentAlignment = Alignment.Center,
        ) { Ph(PhIcon.x, PhWeight.Bold, 12.dp, c.textSecondary, stringResource(R.string.dismiss)) }
    }
}

/** The darkest card on Home: a transfer in flight, right under the balance (iOS `liveTransfer`). */
@Composable
fun LiveTransferCard(transfer: TransferItem, onOpen: () -> Unit) {
    val c = BTheme.colors
    val locale = java.util.Locale.getDefault()
    val initials = transfer.recipientName.split(' ').filter { it.isNotEmpty() }.take(2).map { it.first() }.joinToString("").uppercase()
    val name = transfer.recipientName
    Column(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.lg)).background(c.ink).pressable(onOpen).padding(BSpacing.md),
        verticalArrangement = Arrangement.spacedBy(BSpacing.md),
    ) {
        Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.sm), verticalAlignment = Alignment.CenterVertically) {
            Box(Modifier.size(44.dp).clip(CircleShape).background(c.onInk.copy(alpha = 0.16f)), contentAlignment = Alignment.Center) {
                Text(initials, style = bType(BTypography.headline), color = c.onInk)
            }
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(stringResource(R.string.on_its_way_to, name), style = bType(BTypography.callout, FontWeight.SemiBold), color = c.onInk.copy(alpha = 0.75f))
                Text(transfer.receive.compact(locale), style = bType(BTypography.title).copy(fontFeatureSettings = "tnum"), color = c.onInk)
            }
            Box(Modifier.size(10.dp).clip(CircleShape).background(c.onInk))
        }
        Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xxs)) {
            repeat(4) { i ->
                Box(Modifier.weight(1f).height(6.dp).clip(CircleShape).background(if (i < 3) c.onInk else c.onInk.copy(alpha = 0.2f)))
            }
        }
        Text(stringResource(R.string.almost_there_it_should_land_in_minutes), style = bType(BTypography.callout), color = c.onInk.copy(alpha = 0.75f))
    }
}

/** A family member asked for a specific amount. Tapping opens the thread, where approving still opens Send for an explicit confirm (iOS `moneyRequestNotice`). */
@Composable
fun MoneyRequestNotice(pending: com.borderless.android.chatpay.PendingMoneyRequest, onOpen: () -> Unit) {
    val c = BTheme.colors
    val locale = java.util.Locale.getDefault()
    val r = pending.request
    Row(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.lg)).background(c.surface).pressable(onOpen).padding(BSpacing.md),
        horizontalArrangement = Arrangement.spacedBy(BSpacing.sm), verticalAlignment = Alignment.CenterVertically,
    ) {
        HomeChip(PhIcon.arrowUUpLeft, c.gold, PhWeight.Fill)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(BSpacing.xxs)) {
            Text(stringResource(R.string.asked_for_3, r.requesterName, r.amount.formatted(locale)), style = bType(BTypography.headline), color = c.textPrimary)
            Text(stringResource(r.purpose.title), style = bType(BTypography.callout), color = c.textSecondary)
        }
        Ph(PhIcon.caretRight, PhWeight.Bold, 14.dp, c.textSecondary)
    }
}

/** A frozen account outranks every other notice on Home (iOS `frozenNotice`). */
@Composable
fun FrozenHomeNotice() {
    val c = BTheme.colors
    Row(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.lg)).background(c.danger.copy(alpha = 0.07f)).padding(horizontal = BSpacing.md, vertical = BSpacing.sm),
        horizontalArrangement = Arrangement.spacedBy(BSpacing.sm), verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(32.dp).clip(CircleShape).background(c.danger.copy(alpha = 0.12f)), contentAlignment = Alignment.Center) { Ph(PhIcon.lock, PhWeight.Fill, 16.dp, c.danger) }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(1.dp)) {
            Text(stringResource(R.string.your_account_is_frozen), style = bType(BTypography.callout), color = c.textPrimary)
            Text(stringResource(R.string.sending_and_adding_money_are_paused_unfr_2), style = bType(BTypography.caption), color = c.textSecondary)
        }
    }
}
