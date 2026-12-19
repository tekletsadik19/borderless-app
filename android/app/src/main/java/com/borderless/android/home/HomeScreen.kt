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
fun HomeScreen(data: HomeData, hidden: Boolean, onToggleHidden: () -> Unit, onAction: (HomeAction) -> Unit) {
    var selected by rememberSaveable { mutableStateOf(0) }
    Column(
        Modifier.fillMaxSize().background(BTheme.colors.background).statusBarsPadding()
            .verticalScroll(rememberScrollState()).padding(horizontal = BSpacing.lg).padding(bottom = BSpacing.xl),
        verticalArrangement = Arrangement.spacedBy(BSpacing.xl),
    ) {
        TopBar(data.firstName) { onAction(HomeAction.Help) }
        WalletCard(data, selected, { selected = it }, hidden, onToggleHidden, onAction)
        RecipientsStrip(data.recipients, onAction)
        ServicesStrip(onAction)
        Activity(data.transfers)
    }
}

sealed interface HomeAction {
    data object Send : HomeAction
    data object AddMoney : HomeAction
    data object Convert : HomeAction
    data object Help : HomeAction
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
private fun TopBar(firstName: String, onHelp: () -> Unit) {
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
                ActionTile(stringResource(R.string.add_money), PhIcon.plus, Modifier.weight(1f)) { onAction(HomeAction.AddMoney) }
                ActionTile(stringResource(R.string.convert), PhIcon.globe, Modifier.weight(1f)) { onAction(HomeAction.Convert) }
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
    Column(Modifier.heightIn(min = 44.dp).pressable(onClick, Role.Tab), verticalArrangement = Arrangement.spacedBy(2.dp)) {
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
    Text(text, style = bType(BTypography.title), color = BTheme.colors.textPrimary)

@Composable
private fun RecipientsStrip(recipients: List<RecipientItem>, onAction: (HomeAction) -> Unit) {
    val c = BTheme.colors
    Column(verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
        SectionTitle(stringResource(R.string.send_to))
        Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(BSpacing.md)) {
            Column(Modifier.width(64.dp).pressable({ onAction(HomeAction.AddRecipient) }), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Box(Modifier.size(56.dp).clip(CircleShape).background(c.accent.copy(alpha = 0.12f)), contentAlignment = Alignment.Center) {
                    Ph(PhIcon.plus, PhWeight.Bold, 22.dp, c.accent)
                }
                Text(stringResource(R.string.new_action), style = bType(BTypography.caption), color = c.textSecondary)
            }
            recipients.forEach { r ->
                Column(Modifier.width(64.dp).pressable({ onAction(HomeAction.Recipient(r.id)) }), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    InitialsAvatar(r.name.split(" ").take(2).map { it.first() }.joinToString(""), 56.dp, dark = false)
                    Text(r.name.substringBefore(' '), style = bType(BTypography.caption), color = c.textPrimary, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
        }
    }
}

@Composable
private fun ServicesStrip(onAction: (HomeAction) -> Unit) {
    val c = BTheme.colors
    Column(verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
        SectionTitle(stringResource(R.string.more_ways_to_help))
        Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            HomeService.entries.forEach { s ->
                Column(
                    Modifier.width(148.dp).clip(RoundedCornerShape(BRadius.lg)).background(c.surface).pressable({ onAction(HomeAction.Service(s)) }).padding(BSpacing.md),
                    verticalArrangement = Arrangement.spacedBy(BSpacing.xs),
                ) {
                    Box(Modifier.size(36.dp).clip(CircleShape).background(c.accent.copy(alpha = 0.12f)), contentAlignment = Alignment.Center) {
                        Ph(s.icon, PhWeight.Regular, 20.dp, c.accent)
                    }
                    Text(stringResource(s.title), style = bType(BTypography.headline), color = c.textPrimary, maxLines = 1)
                    Text(stringResource(s.subtitle), style = bType(BTypography.caption), color = c.textSecondary, minLines = 2, maxLines = 2)
                }
            }
        }
    }
}

@Composable
private fun Activity(transfers: List<TransferItem>) {
    val c = BTheme.colors
    Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
        SectionTitle(stringResource(R.string.recent_activity))
        Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.lg)).background(c.surface)) {
            transfers.forEachIndexed { i, t ->
                TransferRow(t)
                if (i < transfers.lastIndex) Box(Modifier.padding(start = 72.dp).fillMaxWidth().height(1.dp).background(c.separator))
            }
        }
    }
}

@Composable
private fun TransferRow(t: TransferItem) {
    val c = BTheme.colors
    val (fg, bg) = when (t.tone) {
        TransferTone.Done -> c.success to c.success.copy(alpha = 0.14f)
        TransferTone.Progress -> c.textPrimary to c.gold.copy(alpha = 0.28f)
        TransferTone.Failed -> c.danger to c.danger.copy(alpha = 0.14f)
    }
    Row(Modifier.fillMaxWidth().heightIn(min = BSize.row + 8.dp).padding(horizontal = BSpacing.md, vertical = BSpacing.xs), verticalAlignment = Alignment.CenterVertically) {
        InitialsAvatar(t.recipientName.split(" ").take(2).map { it.first() }.joinToString(""), dark = false, size = 44.dp)
        Spacer(Modifier.width(BSpacing.sm))
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(t.recipientName, style = bType(BTypography.headline), color = c.textPrimary, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                StatusPill(t.statusLabel, fg, bg)
                Text(t.whenLabel, style = bType(BTypography.caption), color = c.textSecondary)
            }
        }
        Column(horizontalAlignment = Alignment.End) {
            Text(t.receive.let { "${it.digits()} ${it.currency}" }, style = bType(BTypography.callout, FontWeight.Bold), color = c.textPrimary)
            Text(t.send.formatted(), style = bType(BTypography.caption), color = c.textSecondary)
        }
    }
}
