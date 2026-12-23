package com.borderless.android.home

import com.borderless.android.R
import androidx.annotation.StringRes
import androidx.compose.ui.res.stringResource
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.foundation.layout.IntrinsicSize
import com.borderless.android.settings.VerificationStatus
import androidx.compose.foundation.layout.widthIn
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.borderless.android.design.BGradient
import com.borderless.android.design.BRadius
import com.borderless.android.design.BSize
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.FlagIcon
import com.borderless.android.design.InitialsAvatar
import com.borderless.android.design.Ph
import com.borderless.android.design.PhIcon
import com.borderless.android.design.PhWeight
import com.borderless.android.design.StatusPill
import com.borderless.android.design.bType
import com.borderless.android.design.pressable

/** Home, in the order a sender's attention runs: how much, how to send, who, what else, what happened. */
@Composable
fun HomeScreen(
    data: HomeData, hidden: Boolean, onToggleHidden: () -> Unit,
    savings: com.borderless.android.savings.SavingsOverview? = null, savingsInvitationDismissed: Boolean = true, onDismissSavingsInvitation: () -> Unit = {},
    pendingRequest: com.borderless.android.chatpay.PendingMoneyRequest? = null,
    today: java.time.LocalDate = java.time.LocalDate.now(),
    frozen: Boolean = false,
    onAction: (HomeAction) -> Unit,
) {
    var selected by rememberSaveable { mutableStateOf(0) }
    var dismissed by remember { mutableStateOf(emptySet<String>()) }
    val blocked = data.verification != VerificationStatus.Verified
    val live = if (blocked) null else liveTransfer(data.transfers)
    val promo = if (frozen) null else HomePromo.next(!blocked, HomeCampaign.upcoming(today), dismissed)
    Column(
        Modifier.fillMaxSize().background(BTheme.colors.background).statusBarsPadding()
            .verticalScroll(rememberScrollState()).padding(horizontal = BSpacing.lg).padding(bottom = BSpacing.xl),
        verticalArrangement = Arrangement.spacedBy(BSpacing.xl),
    ) {
        TopBar(data.firstName, onHelp = { onAction(HomeAction.Help) }, onNotifications = { onAction(HomeAction.Notifications) })
        WalletCard(data, selected, { selected = it }, hidden, onToggleHidden, onAction)
        com.borderless.android.savings.SavingsHomeCard(savings, hidden, onOpen = { onAction(HomeAction.Service(HomeService.Savings)) }, onAdd = { onAction(HomeAction.SavingsAdd) })
        // One thing needs attention at a time: what blocks sending, then a transfer in flight, then a nudge.
        if (frozen) FrozenHomeNotice()
        else VerificationBanner(data.verification) { onAction(HomeAction.Verify) }
        // A family request outranks a transfer in flight, but never what blocks sending.
        if (frozen) Unit
        else if (!blocked && pendingRequest != null) MoneyRequestNotice(pendingRequest) { onAction(HomeAction.OpenThread(pendingRequest.recipientId)) }
        else if (live != null) LiveTransferCard(live) { onAction(HomeAction.OpenTransfer(live.id)) }
        (promo as? HomePromo.Campaign)?.let { HomePromoCard(it, { onAction(HomeAction.Send) }) { dismissed = dismissed + it.id } }
        RecipientsStrip(data.recipients, onAction)
        ServicesStrip(onAction)
        (promo as? HomePromo.Invite)?.let { HomePromoCard(it, { onAction(HomeAction.Invite) }) { dismissed = dismissed + it.id } }
        Activity(data.transfers) { onAction(HomeAction.AllActivity) }
        if (!savingsInvitationDismissed) com.borderless.android.savings.SavingsInvitation(savings, onOpen = { onAction(HomeAction.Service(HomeService.Savings)) }, onDismiss = onDismissSavingsInvitation)
    }
}

sealed interface HomeAction {
    data object Send : HomeAction
    data class AddMoney(val currency: String) : HomeAction
    data class Convert(val currency: String) : HomeAction
    data object Help : HomeAction
    data object Notifications : HomeAction
    data object Verify : HomeAction
    data class OpenTransfer(val id: String) : HomeAction
    data class OpenThread(val recipientId: String) : HomeAction
    data object Invite : HomeAction
    data object AllActivity : HomeAction
    /** The plus on the Savings card: opens Savings straight on the add page. */
    data object SavingsAdd : HomeAction
    data object AddRecipient : HomeAction
    data object AddCurrency : HomeAction
    data class Service(val service: HomeService) : HomeAction
    data class Recipient(val id: String) : HomeAction
}

enum class HomeService(@StringRes val title: Int, @StringRes val subtitle: Int, val icon: PhIcon) {
    Bills(R.string.pay_a_bill, R.string.school_medical_utilities, PhIcon.fileText),
    FamilyPot(R.string.family_pot, R.string.chip_in_together, PhIcon.users),
    Recurring(R.string.recurring, R.string.send_on_a_schedule, PhIcon.clock),
    RateAlerts(R.string.rate_alerts, R.string.send_at_your_rate, PhIcon.bellRinging),
    Split(R.string.split_a_send, R.string.several_people_one_send, PhIcon.arrowsSplit),
    Card(R.string.card, R.string.spend_from_your_wallet, PhIcon.creditCard),
    Savings(R.string.savings, R.string.earn_while_it_waits, PhIcon.piggyBank),
}

@Composable
private fun TopBar(firstName: String, onHelp: () -> Unit, onNotifications: () -> Unit) {
    val c = BTheme.colors
    Row(Modifier.fillMaxWidth().padding(top = BSpacing.xs).heightIn(min = BSize.topBar), verticalAlignment = Alignment.CenterVertically) {
        InitialsAvatar(firstName.take(2).uppercase(), BSize.avatar + 4.dp)
        Spacer(Modifier.width(BSpacing.sm))
        Column(Modifier.weight(1f)) {
            Text("Selam", style = bType(BTypography.callout), color = c.textSecondary)
            Text(firstName, style = bType(BTypography.title), color = c.textPrimary, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        Box(
            Modifier.size(BSize.avatar).clip(CircleShape).background(c.surface).pressable(onHelp),
            contentAlignment = Alignment.Center,
        ) { Ph(PhIcon.chatCircleDots, PhWeight.Regular, 22.dp, description = stringResource(R.string.help)) }
        Spacer(Modifier.width(BSpacing.xs))
        Box(
            Modifier.size(BSize.avatar).clip(CircleShape).background(c.surface).pressable(onNotifications),
            contentAlignment = Alignment.Center,
        ) { Ph(PhIcon.bellRinging, PhWeight.Regular, 22.dp, description = stringResource(R.string.notifications)) }
    }
}

/** One total in euro, every balance as a tab, one primary pill and two quiet tiles. */
@Composable
private fun WalletCard(
    data: HomeData, selected: Int, onSelect: (Int) -> Unit,
    hidden: Boolean, onToggleHidden: () -> Unit, onAction: (HomeAction) -> Unit,
) {
    val c = BTheme.colors
    Column(verticalArrangement = Arrangement.spacedBy(BSpacing.md)) {
        Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xxs)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(stringResource(R.string.total_balance), style = bType(BTypography.callout), color = c.textSecondary)
                Box(Modifier.size(36.dp).pressable(onToggleHidden), contentAlignment = Alignment.Center) {
                    Ph(if (hidden) PhIcon.eyeSlash else PhIcon.eye, PhWeight.Regular, 18.dp, c.textSecondary, if (hidden) stringResource(R.string.show_balances) else stringResource(R.string.hide_balances))
                }
            }
            AnimatedContent(hidden, transitionSpec = { fadeIn(tween(180)) togetherWith fadeOut(tween(120)) }, label = "total") { isHidden ->
                if (isHidden) Mask(30.dp, c.textPrimary, Modifier.height(52.dp))
                else Row(verticalAlignment = Alignment.Bottom) {
                    Text(Money.symbols[data.totalEuro.currency] ?: "", style = bType(BTypography.title, FontWeight.Normal), color = c.textSecondary, modifier = Modifier.padding(bottom = 6.dp, end = 2.dp))
                    Text(data.totalEuro.digits(fraction = 0), style = bType(BTypography.display), color = c.textPrimary, maxLines = 1)
                }
            }
        }
        Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(BSpacing.lg)) {
            data.balances.forEachIndexed { i, b -> BalanceTab(b, i == selected, hidden) { onSelect(i) } }
            Box(Modifier.size(44.dp).pressable({ onAction(HomeAction.AddCurrency) }), contentAlignment = Alignment.CenterStart) {
                Ph(PhIcon.plus, PhWeight.Bold, 16.dp, c.textSecondary, stringResource(R.string.add_a_currency))
            }
        }
        Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            Row(
                Modifier.fillMaxWidth().heightIn(min = BSize.button).clip(CircleShape).background(BGradient.accent(c)).pressable({ onAction(HomeAction.Send) }),
                horizontalArrangement = Arrangement.Center, verticalAlignment = Alignment.CenterVertically,
            ) {
                Ph(PhIcon.paperPlaneTilt, PhWeight.Fill, 20.dp, c.onAccent)
                Spacer(Modifier.width(BSpacing.xs))
                Text(stringResource(R.string.send_money), style = bType(BTypography.headline), color = c.onAccent)
            }
            Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                ActionTile(stringResource(R.string.add_money), PhIcon.plus, Modifier.weight(1f)) { onAction(HomeAction.AddMoney(data.balances.getOrNull(selected)?.code ?: "EUR")) }
                ActionTile(stringResource(R.string.convert), PhIcon.globe, Modifier.weight(1f)) { onAction(HomeAction.Convert(data.balances.getOrNull(selected)?.code ?: "EUR")) }
            }
        }
    }
}

/** A hidden amount is four centred asterisks, the familiar "kept private" mark. */
@Composable
private fun Mask(size: androidx.compose.ui.unit.Dp, color: Color, modifier: Modifier = Modifier) {
    Row(modifier, horizontalArrangement = Arrangement.spacedBy(size * 0.12f), verticalAlignment = Alignment.CenterVertically) {
        repeat(4) { Ph(PhIcon.asterisk, PhWeight.Bold, size, color) }
    }
}

@Composable
private fun BalanceTab(balance: Balance, selected: Boolean, hidden: Boolean, onClick: () -> Unit) {
    val c = BTheme.colors
    Column(Modifier.width(IntrinsicSize.Max).heightIn(min = 44.dp).pressable(onClick, Role.Tab), verticalArrangement = Arrangement.spacedBy(2.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            FlagIcon(balance.flag, 16.dp)
            Spacer(Modifier.width(6.dp))
            Text(balance.code, style = bType(BTypography.caption), color = c.textSecondary)
        }
        if (hidden) Mask(12.dp, if (selected) c.textPrimary else c.textSecondary, Modifier.height(20.dp))
        else Text(
            balance.money.formatted(),
            style = bType(BTypography.callout, if (selected) FontWeight.Bold else FontWeight.Normal),
            color = if (selected) c.textPrimary else c.textSecondary,
        )
        Box(Modifier.fillMaxWidth().height(2.dp).clip(CircleShape).background(if (selected) c.accent else Color.Transparent))
    }
}

@Composable
private fun ActionTile(title: String, icon: PhIcon, modifier: Modifier, onClick: () -> Unit) {
    val c = BTheme.colors
    Row(
        modifier.heightIn(min = 56.dp).clip(RoundedCornerShape(BRadius.md)).background(c.surface).pressable(onClick),
        horizontalArrangement = Arrangement.Center, verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(32.dp).clip(CircleShape).background(c.accent.copy(alpha = 0.12f)), contentAlignment = Alignment.Center) {
            Ph(icon, PhWeight.Bold, 18.dp, c.accent)
        }
        Spacer(Modifier.width(BSpacing.xs))
        Text(title, style = bType(BTypography.callout, FontWeight.SemiBold), color = c.textPrimary, maxLines = 1)
    }
}

@Composable
private fun SectionTitle(text: String) =
    Text(text, style = bType(BTypography.headline), color = BTheme.colors.textPrimary)

@Composable
private fun RecipientsStrip(recipients: List<RecipientItem>, onAction: (HomeAction) -> Unit) {
    val c = BTheme.colors
    Column(verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
        SectionTitle(stringResource(R.string.send_again))
        Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(BSpacing.md), verticalAlignment = Alignment.Top) {
            Column(Modifier.width(64.dp).pressable({ onAction(HomeAction.AddRecipient) }), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                // A dashed ring says "empty slot", unlike the filled circles for people.
                Box(Modifier.size(56.dp).drawBehind {
                    drawCircle(c.accent, style = Stroke(1.5.dp.toPx(), pathEffect = PathEffect.dashPathEffect(floatArrayOf(4.dp.toPx(), 4.dp.toPx()))))
                }, contentAlignment = Alignment.Center) { Ph(PhIcon.plus, PhWeight.Bold, 22.dp, c.accent) }
                Text(stringResource(R.string.add), style = bType(BTypography.caption), color = c.textPrimary)
            }
            recipients.forEach { r ->
                Column(Modifier.width(64.dp).pressable({ onAction(HomeAction.Recipient(r.id)) }), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                    Box(Modifier.size(56.dp).clip(CircleShape).background(c.surface), contentAlignment = Alignment.Center) {
                        Text(r.name.split(" ").take(2).map { it.first() }.joinToString("").uppercase(), style = bType(BTypography.headline), color = c.accent)
                    }
                    Text(r.name, style = bType(BTypography.caption), color = c.textPrimary, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
        }
    }
}

/** Shown directly, not tucked behind another tap: rounded-square tiles, the same footprint as "Send again". */
@Composable
private fun ServicesStrip(onAction: (HomeAction) -> Unit) {
    val c = BTheme.colors
    Column(verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
        SectionTitle(stringResource(R.string.more_ways_to_send))
        Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
            HomeService.entries.forEach { s ->
                Column(Modifier.pressable({ onAction(HomeAction.Service(s)) }), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                    Box(Modifier.size(56.dp).clip(RoundedCornerShape(BRadius.md)).background(c.surface), contentAlignment = Alignment.Center) {
                        Ph(s.icon, PhWeight.Regular, 22.dp, c.accent)
                    }
                    Text(stringResource(s.title), style = bType(BTypography.caption), color = c.textPrimary, maxLines = 1, overflow = TextOverflow.Ellipsis, textAlign = TextAlign.Center, modifier = Modifier.width(76.dp))
                }
            }
        }
    }
}

/** The one card with colour: blue and confident, one white button, and why it is safe (iOS `HomeBannerView`). */
@Composable
private fun VerificationBanner(status: VerificationStatus, onVerify: () -> Unit) {
    val c = BTheme.colors
    when (status) {
        VerificationStatus.Verified -> Unit
        VerificationStatus.NotStarted -> Column(
            Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(Brush.linearGradient(listOf(c.heroStart, c.heroEnd))).padding(BSpacing.sm + 4.dp),
            verticalArrangement = Arrangement.spacedBy(BSpacing.sm),
        ) {
            Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.sm), verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.size(36.dp).clip(CircleShape).background(Color.White.copy(alpha = 0.18f)), contentAlignment = Alignment.Center) { Ph(PhIcon.shieldCheck, PhWeight.Fill, 18.dp, Color.White) }
                Column(verticalArrangement = Arrangement.spacedBy(1.dp)) {
                    Text(stringResource(R.string.verify_your_identity), style = bType(BTypography.headline), color = c.onHero)
                    Text(stringResource(R.string.a_photo_of_your_id_and_a_quick_selfie_en), style = bType(BTypography.caption), color = c.onHeroMuted)
                }
            }
            Box(Modifier.fillMaxWidth().heightIn(min = 40.dp).clip(CircleShape).background(Color.White).pressable(onVerify), contentAlignment = Alignment.Center) {
                Text(stringResource(R.string.verify_now), style = bType(BTypography.callout, FontWeight.SemiBold), color = c.heroEnd)
            }
        }
        VerificationStatus.Pending -> Row(
            Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.lg)).background(c.surface).padding(BSpacing.md),
            horizontalArrangement = Arrangement.spacedBy(BSpacing.sm), verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(Modifier.size(44.dp).clip(RoundedCornerShape(12.dp)).background(c.gold.copy(alpha = 0.14f)), contentAlignment = Alignment.Center) { Ph(PhIcon.clock, PhWeight.Fill, 22.dp, c.gold) }
            Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xxs)) {
                Text(stringResource(R.string.we_re_reviewing_your_documents), style = bType(BTypography.headline), color = c.textPrimary)
                Text(stringResource(R.string.this_usually_takes_up_to_a_day_we_ll_not), style = bType(BTypography.callout), color = c.textSecondary)
            }
        }
    }
}

private const val ACTIVITY_LIMIT = 3

@Composable
private fun Activity(transfers: List<TransferItem>, onSeeAll: () -> Unit) {
    val c = BTheme.colors
    Column(verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            Box(Modifier.weight(1f)) { SectionTitle(stringResource(R.string.activity)) }
            if (transfers.size > ACTIVITY_LIMIT) Box(Modifier.heightIn(min = 44.dp).widthIn(min = 44.dp).pressable(onSeeAll), contentAlignment = Alignment.CenterEnd) {
                Text(stringResource(R.string.see_all), style = bType(BTypography.callout, FontWeight.SemiBold), color = c.accent)
            }
        }
        Column { transfers.take(ACTIVITY_LIMIT).forEach { TransferRow(it) } }
    }
}

/** Plain coloured words, not a pill: the list stays quiet (iOS `TransferRow`). */
@Composable
private fun TransferRow(t: TransferItem) {
    val c = BTheme.colors
    val failed = t.tone == TransferTone.Failed
    val tone = when (t.tone) { TransferTone.Done -> c.success; TransferTone.Progress -> c.textPrimary; TransferTone.Failed -> c.danger }
    Row(Modifier.fillMaxWidth().heightIn(min = BSize.row), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
        Box(Modifier.size(44.dp).clip(CircleShape).background(c.surface), contentAlignment = Alignment.Center) {
            Text(t.recipientName.split(" ").take(2).map { it.first() }.joinToString("").uppercase(), style = bType(BTypography.headline), color = if (failed) c.danger else c.accent)
        }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Text(t.recipientName, style = bType(BTypography.headline), color = c.textPrimary, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                Text(stringResource(t.statusRes), style = bType(BTypography.caption, FontWeight.SemiBold), color = tone)
                Text("·", style = bType(BTypography.caption), color = c.textSecondary)
                Text(com.borderless.android.activity.dayLabel(t.createdAt), style = bType(BTypography.caption), color = c.textSecondary)
            }
        }
        Column(horizontalAlignment = Alignment.End, verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Text(
                t.receive.let { "${it.digits(fraction = 0)} ${it.currency}" }, style = bType(BTypography.headline).copy(fontFeatureSettings = "tnum"),
                color = if (failed) c.textSecondary else c.textPrimary,
                textDecoration = if (failed) TextDecoration.LineThrough else null,
            )
            Text(t.send.formatted(), style = bType(BTypography.caption).copy(fontFeatureSettings = "tnum"), color = c.textSecondary)
        }
    }
}
