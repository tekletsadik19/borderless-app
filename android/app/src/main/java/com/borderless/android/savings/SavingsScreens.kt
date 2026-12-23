package com.borderless.android.savings

import androidx.compose.foundation.Canvas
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
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.fragment.app.FragmentActivity
import com.borderless.android.R
import com.borderless.android.design.BFlow
import com.borderless.android.design.BGradient
import com.borderless.android.design.BRadius
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.ButtonStyle
import com.borderless.android.design.Ph
import com.borderless.android.design.PhIcon
import com.borderless.android.design.PhWeight
import com.borderless.android.design.PrimaryButton
import com.borderless.android.design.Spinner
import com.borderless.android.design.bType
import com.borderless.android.design.pressable
import com.borderless.android.security.BiometricGate
import com.borderless.android.services.ServiceAmountField
import com.borderless.android.services.ServiceDivider
import com.borderless.android.services.ServiceEmpty
import com.borderless.android.services.ServiceGroup
import com.borderless.android.services.ServicePage
import com.borderless.android.wallet.WalletRepository
import com.borderless.android.wallet.WalletSuccess
import com.borderless.android.wallet.WalletTopBar
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import kotlin.coroutines.resume
import kotlinx.coroutines.launch
import kotlinx.coroutines.suspendCancellableCoroutine

/**
 * Savings: a balance that earns a variable rate while it waits (iOS `SavingsView`). The rate is always shown as
 * variable and dated, never as a promise. [startAdding] opens the add page at once; a positive value is typed in.
 */
@Composable
fun SavingsFlow(
    repo: SavingsRepository, wallet: WalletRepository, frozen: Boolean, biometrics: Boolean,
    startAdding: Int? = null, onDismiss: () -> Unit,
) {
    val scope = rememberCoroutineScope()
    val activity = LocalContext.current as? FragmentActivity
    val title = stringResource(R.string.borderless)
    val model = remember {
        SavingsModel(repo, wallet, scope, frozen = { frozen }, confirm = { reason ->
            if (!biometrics || activity == null || !BiometricGate.available(activity)) true
            else suspendCancellableCoroutine { cont -> BiometricGate.authenticate(activity, title, reason) { ok -> if (cont.isActive) cont.resume(ok) } }
        })
    }
    val s by model.state.collectAsState()
    var move by rememberSaveable { mutableStateOf<SavingsDirection?>(null) }
    var started by rememberSaveable { mutableStateOf(false) }
    LaunchedEffect(Unit) {
        model.load()
        if (startAdding != null && !started) { started = true; model.prefill(if (startAdding > 0) startAdding else null); move = SavingsDirection.Deposited }
    }
    BFlow(onDismiss) { close ->
        val direction = move
        if (direction != null) AmountPage(direction, model, s, wallet) { move = null; scope.launch { model.load() } }
        else SavingsPage(model, s, close) { model.clearMessage(); move = it }
    }
}

@Composable
private fun messageText(m: SavingsMessage) = when (m) {
    SavingsMessage.WalletShort -> stringResource(R.string.your_balance_doesn_t_hold_that_much)
    SavingsMessage.SavingsShort -> stringResource(R.string.savings_doesn_t_hold_that_much)
    SavingsMessage.NotConfirmed -> stringResource(R.string.that_wasn_t_confirmed_so_nothing_moved)
    SavingsMessage.OnHold -> stringResource(R.string.your_account_is_on_hold_so_nothing_can_m)
    SavingsMessage.CouldNotReach -> stringResource(R.string.we_couldn_t_reach_savings_nothing_was_mo)
    SavingsMessage.Busy -> stringResource(R.string.savings_is_busy_right_now_your_money_has)
    SavingsMessage.Declined -> stringResource(R.string.that_move_was_declined_your_money_hasn_t)
    SavingsMessage.Other -> stringResource(R.string.that_didn_t_go_through_your_money_hasn_t)
}

@Composable
private fun SavingsPage(model: SavingsModel, s: SavingsState, close: () -> Unit, onMove: (SavingsDirection) -> Unit) {
    val c = BTheme.colors
    val locale = LocalConfiguration.current.locales[0]
    val overview = s.overview
    ServicePage(
        stringResource(R.string.savings), onBack = close, subtitle = stringResource(R.string.earn_while_your_money_waits),
        footer = if (overview == null) null else ({
            Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                Box(Modifier.weight(1f)) { PrimaryButton(stringResource(R.string.add_to_savings), icon = PhIcon.plus) { onMove(SavingsDirection.Deposited) } }
                if (overview.balance.minorUnits > 0) Box(Modifier.weight(1f)) { PrimaryButton(stringResource(R.string.withdraw), style = ButtonStyle.Outline, icon = PhIcon.arrowUUpLeft) { onMove(SavingsDirection.Withdrawn) } }
            }
        }),
    ) {
        when {
            s.loading -> Box(Modifier.fillMaxWidth().heightIn(min = 200.dp), contentAlignment = Alignment.Center) { Spinner() }
            overview != null -> {
                BalanceCard(overview, locale)
                s.message?.let { Text(messageText(it), style = bType(BTypography.callout), color = c.danger) }
                if (s.isEmpty) ServiceEmpty(PhIcon.piggyBank, stringResource(R.string.put_idle_money_to_work), stringResource(R.string.money_you_move_here_earns_a_variable_rat))
                else {
                    Stats(overview, locale)
                    if (overview.recentCredits.size > 1) DailyChart(overview, locale)
                    History(overview, locale)
                }
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.Top) {
                    Box(Modifier.padding(top = 1.dp)) { Ph(PhIcon.warningCircle, PhWeight.Regular, 14.dp, c.textSecondary) }
                    Text(stringResource(R.string.the_rate_is_variable_and_can_change_it_i), style = bType(BTypography.caption), color = c.textSecondary)
                }
            }
            else -> {
                ServiceEmpty(PhIcon.warningCircle, stringResource(R.string.we_couldn_t_load_your_savings), stringResource(R.string.check_your_connection_and_try_again))
                val scope = rememberCoroutineScope()
                PrimaryButton(stringResource(R.string.try_again), style = ButtonStyle.Outline) { scope.launch { model.load() } }
            }
        }
    }
}

@Composable
private fun BalanceCard(o: SavingsOverview, locale: java.util.Locale) {
    val c = BTheme.colors
    val date = remember(locale) { DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM).withLocale(locale) }
    Column(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.lg)).background(BGradient.hero(c)).padding(BSpacing.lg).semantics(mergeDescendants = true) {},
        verticalArrangement = Arrangement.spacedBy(BSpacing.xs),
    ) {
        Text(stringResource(R.string.savings_balance), style = bType(BTypography.callout, FontWeight.SemiBold), color = c.onHeroMuted)
        Text(o.balance.formatted(locale), style = bType(BTypography.display).copy(fontFeatureSettings = "tnum"), color = c.onHero, maxLines = 1)
        Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs), verticalAlignment = Alignment.CenterVertically) {
            Ph(PhIcon.trendUp, PhWeight.Bold, 14.dp, c.onHero)
            if (o.rateAvailable) Text(stringResource(R.string.a_year, o.ratePercent(locale)), style = bType(BTypography.callout, FontWeight.SemiBold), color = c.onHero)
            else Text(stringResource(R.string.the_rate_isn_t_available_right_now), style = bType(BTypography.callout), color = c.onHero)
        }
        o.rateAsOf?.let { Text(stringResource(R.string.variable_rate_as_of, it.format(date)), style = bType(BTypography.caption), color = c.onHeroMuted) }
    }
}

@Composable
private fun Stats(o: SavingsOverview, locale: java.util.Locale) {
    val yearly = SavingsFormat.yearlyEstimate(o.balance, o.annualBasisPoints)
    Row(Modifier.fillMaxWidth().height(androidx.compose.foundation.layout.IntrinsicSize.Max), horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
        Box(Modifier.weight(1f)) { StatTile(stringResource(R.string.earned_this_month), "+" + o.earnedThisMonth.formatted(locale), BTheme.colors.success) }
        if (o.rateAvailable) Box(Modifier.weight(1f)) { StatTile(stringResource(R.string.about_a_year_at_today_s_rate), "+" + yearly.formatted(locale), BTheme.colors.accent) }
    }
}

@Composable
private fun StatTile(title: String, value: String, tint: androidx.compose.ui.graphics.Color) {
    val c = BTheme.colors
    Column(
        Modifier.fillMaxWidth().heightIn(min = 90.dp).clip(RoundedCornerShape(BRadius.md)).background(c.surface).padding(BSpacing.md).semantics(mergeDescendants = true) {},
        verticalArrangement = Arrangement.spacedBy(BSpacing.xxs),
    ) {
        Text(title, style = bType(BTypography.caption), color = c.textSecondary)
        Text(value, style = bType(BTypography.title).copy(fontFeatureSettings = "tnum"), color = tint, maxLines = 1)
    }
}

/** One bar a day, oldest to newest, with the latest in full colour. */
@Composable
private fun DailyChart(o: SavingsOverview, locale: java.util.Locale) {
    val c = BTheme.colors
    val days = o.recentCredits.reversed()
    val peak = (days.maxOf { it.amount.minorUnits }.coerceAtLeast(1)) * 1.25f
    val summary = days.joinToString(", ") { it.amount.formatted(locale) }
    val dayFormat = remember(locale) { DateTimeFormatter.ofPattern("d", locale) }
    Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(c.surface).padding(BSpacing.md), verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
        Text(stringResource(R.string.daily_earnings), style = bType(BTypography.headline), color = c.textPrimary)
        Canvas(Modifier.fillMaxWidth().height(96.dp).semantics { contentDescription = summary }) {
            val slot = size.width / days.size
            val bar = slot * 0.6f
            days.forEachIndexed { i, d ->
                val h = size.height * (d.amount.minorUnits / peak)
                drawRoundRect(
                    c.accent.copy(alpha = if (i == days.lastIndex) 1f else 0.35f),
                    Offset(i * slot + (slot - bar) / 2, size.height - h), Size(bar, h), CornerRadius(4.dp.toPx()),
                )
            }
        }
        Row(Modifier.fillMaxWidth()) { days.forEach { d -> Text(d.day.format(dayFormat), style = bType(BTypography.caption), color = c.textSecondary, modifier = Modifier.weight(1f), textAlign = androidx.compose.ui.text.style.TextAlign.Center) } }
    }
}

@Composable
private fun History(o: SavingsOverview, locale: java.util.Locale) {
    val c = BTheme.colors
    var open by rememberSaveable { mutableStateOf(false) }
    val day = remember(locale) { DateTimeFormatter.ofPattern("d MMM", locale) }
    Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
        Row(
            Modifier.fillMaxWidth().heightIn(min = 44.dp).pressable({ open = !open }, Role.Button),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.xs),
        ) {
            Text(if (open) stringResource(R.string.hide_every_day) else stringResource(R.string.show_every_day), style = bType(BTypography.callout, FontWeight.SemiBold), color = c.accent)
            Ph(if (open) PhIcon.caretDown else PhIcon.caretRight, PhWeight.Bold, 12.dp, c.accent)
        }
        if (open) ServiceGroup {
            o.recentCredits.forEachIndexed { i, credit ->
                Row(Modifier.fillMaxWidth().heightIn(min = 48.dp).padding(horizontal = BSpacing.sm).semantics(mergeDescendants = true) {}, verticalAlignment = Alignment.CenterVertically) {
                    Text(credit.day.format(day), style = bType(BTypography.callout), color = c.textSecondary, modifier = Modifier.weight(1f))
                    Text("+" + credit.amount.formatted(locale), style = bType(BTypography.callout, FontWeight.SemiBold).copy(fontFeatureSettings = "tnum"), color = c.success)
                }
                if (i != o.recentCredits.lastIndex) ServiceDivider(BSpacing.sm)
            }
        }
    }
}

private data class MoveReceipt(val direction: SavingsDirection, val moved: com.borderless.android.home.Money, val balance: com.borderless.android.home.Money)

/** The amount to move, in whole euro: one-tap amounts, a plain preview, and a confirmation that says where the money is now. */
@Composable
private fun AmountPage(direction: SavingsDirection, model: SavingsModel, s: SavingsState, wallet: WalletRepository, onClose: () -> Unit) {
    val c = BTheme.colors
    val locale = LocalConfiguration.current.locales[0]
    val scope = rememberCoroutineScope()
    val balances by wallet.balances.collectAsState()
    val adding = direction == SavingsDirection.Deposited
    var text by rememberSaveable { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var receipt by remember { mutableStateOf<MoveReceipt?>(null) }
    LaunchedEffect(Unit) { if (adding && text.isEmpty()) model.takePrefill()?.let { text = it.toString() } }
    val euros = text.toLongOrNull() ?: 0
    val walletMoney = com.borderless.android.home.Money.eur(balances[com.borderless.android.wallet.Currency.EUR] ?: 0)
    val limit = (if (adding) walletMoney else s.savingsBalance).minorUnits / 100
    val bps = s.overview?.takeIf { it.rateAvailable }?.annualBasisPoints
    val reason = if (adding) stringResource(R.string.confirm_adding_to_savings) else stringResource(R.string.confirm_withdrawing_from_savings)

    val r = receipt
    if (r != null) {
        val added = r.direction == SavingsDirection.Deposited
        WalletSuccess(
            headline = if (added) stringResource(R.string.added_to_savings, r.moved.formatted(locale)) else stringResource(R.string.withdrawn, r.moved.formatted(locale)),
            detail = if (added) stringResource(R.string.your_savings_balance_is_now, r.balance.formatted(locale)) else stringResource(R.string.it_s_back_in_your_balance_savings_now_ho, r.balance.formatted(locale)),
            rows = buildList {
                add(stringResource(R.string.savings_balance) to r.balance.formatted(locale))
                s.overview?.takeIf { it.rateAvailable }?.let { add(stringResource(R.string.rate) to stringResource(R.string.a_year_variable, it.ratePercent(locale))) }
            },
            secondaryTitle = if (added) stringResource(R.string.add_more) else stringResource(R.string.withdraw_more),
            onSecondary = { text = ""; receipt = null }, onDone = onClose, topBar = { WalletTopBar(onClose) },
        )
        return
    }
    ServicePage(
        title = if (adding) stringResource(R.string.add_to_savings) else stringResource(R.string.withdraw), onBack = onClose,
        subtitle = if (adding) stringResource(R.string.moves_from_your_balance_you_can_take_it) else stringResource(R.string.goes_back_to_your_balance),
        footer = {
            PrimaryButton(if (adding) stringResource(R.string.add) else stringResource(R.string.withdraw), enabled = euros in 1..limit && !busy, loading = busy) {
                busy = true
                scope.launch {
                    val moving = com.borderless.android.home.Money.eur(euros * 100)
                    val ok = if (adding) model.moveIn(euros, reason) else model.moveOut(euros, reason)
                    busy = false
                    if (ok) receipt = MoveReceipt(direction, moving, model.state.value.savingsBalance)
                }
            }
        },
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            ServiceAmountField("€", "0", text, { text = it })
            Text(if (adding) stringResource(R.string.in_your_balance, walletMoney.formatted(locale)) else stringResource(R.string.in_savings, s.savingsBalance.formatted(locale)), style = bType(BTypography.caption), color = c.textSecondary)
        }
        Chips(limit, text) { text = it }
        if (euros in 1..limit) Row(
            Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(c.surface).padding(BSpacing.md).semantics(mergeDescendants = true) {},
            horizontalArrangement = Arrangement.spacedBy(BSpacing.sm), verticalAlignment = Alignment.Top,
        ) {
            Box(Modifier.size(36.dp).clip(CircleShape).background(c.accent.copy(alpha = 0.12f)), contentAlignment = Alignment.Center) { Ph(if (adding) PhIcon.trendUp else PhIcon.check, PhWeight.Bold, 16.dp, c.accent) }
            Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                when {
                    adding && bps != null -> {
                        Text(stringResource(R.string.about_a_year, SavingsFormat.yearlyEstimate(com.borderless.android.home.Money.eur(euros * 100), bps).formatted(locale)), style = bType(BTypography.headline), color = c.textPrimary)
                        Text(stringResource(R.string.at_today_s_rate_it_can_change), style = bType(BTypography.caption), color = c.textSecondary)
                    }
                    adding -> Text(stringResource(R.string.earns_a_variable_rate_while_it_waits), style = bType(BTypography.headline), color = c.textPrimary)
                    else -> {
                        Text(stringResource(R.string.back_in_your_balance_right_away), style = bType(BTypography.headline), color = c.textPrimary)
                        Text(stringResource(R.string.it_stops_earning_from_now), style = bType(BTypography.caption), color = c.textSecondary)
                    }
                }
            }
        }
        s.message?.let { Text(messageText(it), style = bType(BTypography.callout), color = c.danger) }
    }
}

@Composable
private fun Chips(limit: Long, text: String, onPick: (String) -> Unit) {
    val locale = LocalConfiguration.current.locales[0]
    val amounts = SavingsFormat.presets(limit)
    Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
        amounts.forEach { a -> Box(Modifier.weight(1f)) { Chip(java.text.NumberFormat.getInstance(locale).format(a), text == a.toString()) { onPick(a.toString()) } } }
        if (limit > 0) Box(Modifier.weight(1f)) { Chip(stringResource(R.string.max), text == limit.toString() && limit.toInt() !in amounts) { onPick(limit.toString()) } }
    }
}

@Composable
private fun Chip(label: String, selected: Boolean, onClick: () -> Unit) {
    val c = BTheme.colors
    Box(
        Modifier.fillMaxWidth().heightIn(min = 40.dp).clip(CircleShape).background(if (selected) c.ink else c.surface).pressable(onClick, Role.RadioButton).semantics { this.selected = selected },
        contentAlignment = Alignment.Center,
    ) { Text(label, style = bType(BTypography.callout, FontWeight.SemiBold).copy(fontFeatureSettings = "tnum"), color = if (selected) c.onInk else c.textPrimary, maxLines = 1) }
}
