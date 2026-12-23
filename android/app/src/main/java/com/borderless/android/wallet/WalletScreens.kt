package com.borderless.android.wallet

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.borderless.android.R
import com.borderless.android.design.BGradient
import com.borderless.android.design.BRadius
import com.borderless.android.design.BSize
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.ButtonStyle
import com.borderless.android.design.FlagIcon
import com.borderless.android.design.NumberPad
import com.borderless.android.design.PadStyle
import com.borderless.android.design.Ph
import com.borderless.android.design.PhIcon
import com.borderless.android.design.PhWeight
import com.borderless.android.design.PrimaryButton
import com.borderless.android.design.ScreenScaffold
import com.borderless.android.design.Spinner
import com.borderless.android.design.SuccessBadge
import com.borderless.android.design.bType
import com.borderless.android.design.pressable
import com.borderless.android.send.SelectionMark

// MARK: Shared pieces (iOS `WalletComponents`)

@Composable
internal fun WalletTopBar(onClose: () -> Unit) {
    Row(Modifier.fillMaxWidth().height(BSize.topBar), verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.offset(x = (-12).dp).size(44.dp).pressable(onClose, Role.Button), contentAlignment = Alignment.Center) {
            Ph(PhIcon.x, PhWeight.Bold, 20.dp, BTheme.colors.textPrimary, stringResource(R.string.close))
        }
    }
}

/** A currency shown as flag and code, optionally a menu to pick another. */
@Composable
private fun CurrencyChip(currency: Currency, choices: List<Currency> = emptyList(), caption: (Currency) -> String = { it.code }, onPick: (Currency) -> Unit = {}) {
    val c = BTheme.colors
    var open by remember { mutableStateOf(false) }
    val menu = choices.size > 1
    Box {
        Row(
            Modifier.heightIn(min = 40.dp).clip(CircleShape).background(c.surface).then(if (menu) Modifier.pressable({ open = true }, Role.DropdownList) else Modifier).padding(horizontal = BSpacing.sm),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.xxs),
        ) {
            FlagIcon(currency.region, 24.dp)
            Text(currency.code, style = bType(BTypography.headline), color = c.textPrimary)
            if (menu) Ph(PhIcon.caretDown, PhWeight.Bold, 12.dp, c.textSecondary)
        }
        DropdownMenu(open, { open = false }, containerColor = c.background, shadowElevation = 8.dp, tonalElevation = 0.dp) {
            choices.forEach { choice ->
                DropdownMenuItem(text = { Text(caption(choice), style = bType(BTypography.body), color = c.textPrimary) }, onClick = { open = false; onPick(choice) })
            }
        }
    }
}

@Composable
private fun SummaryLine(title: String, value: String, emphasized: Boolean = false, tint: Color? = null) {
    val c = BTheme.colors
    val token = if (emphasized) BTypography.headline else BTypography.callout
    Row(Modifier.fillMaxWidth().semantics(mergeDescendants = true) {}, verticalAlignment = Alignment.CenterVertically) {
        Text(title, style = bType(token), color = if (emphasized) c.textPrimary else c.textSecondary, modifier = Modifier.weight(1f).padding(end = BSpacing.sm))
        Text(value, style = bType(token).copy(fontFeatureSettings = "tnum"), color = tint ?: c.textPrimary, textAlign = TextAlign.End)
    }
}

@Composable
private fun SoftCard(content: @Composable () -> Unit) {
    Column(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(BTheme.colors.surface).padding(BSpacing.md),
        verticalArrangement = Arrangement.spacedBy(BSpacing.sm),
    ) { content() }
}

@Composable
private fun Hairline() { Box(Modifier.fillMaxWidth().height(1.dp).background(BTheme.colors.separator)) }

@Composable
private fun AmountText(symbol: String, display: String, empty: Boolean, modifier: Modifier = Modifier) {
    val c = BTheme.colors
    val tint = if (empty) c.textSecondary.copy(alpha = 0.4f) else c.textPrimary
    Row(modifier, verticalAlignment = Alignment.Top) {
        Text(symbol, style = bType(BTypography.title, FontWeight.Normal), color = if (empty) tint else c.textSecondary, modifier = Modifier.padding(top = 6.dp, end = 6.dp))
        Text(display, style = bType(BTypography.display), color = tint, maxLines = 1)
    }
}

@Composable
private fun symbolOf(c: Currency) = com.borderless.android.home.Money.symbols[c.code] ?: c.code

@Composable
internal fun WalletProcessing(title: String, detail: String) {
    val c = BTheme.colors
    Column(
        Modifier.fillMaxSize().padding(horizontal = BSpacing.lg).semantics(mergeDescendants = true) {},
        horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(BSpacing.md, Alignment.CenterVertically),
    ) {
        Spinner(c.accent, 44.dp)
        Text(title, style = bType(BTypography.title), color = c.textPrimary, textAlign = TextAlign.Center)
        Text(detail, style = bType(BTypography.callout), color = c.textSecondary, textAlign = TextAlign.Center)
    }
}

/** The last screen of a wallet flow: what changed, and a reference to keep. */
@Composable
internal fun WalletSuccess(headline: String, detail: String, rows: List<Pair<String, String>>, secondaryTitle: String, onSecondary: () -> Unit, onDone: () -> Unit, topBar: @Composable () -> Unit) {
    val c = BTheme.colors
    ScreenScaffold(topBar = topBar, footer = {
        Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            PrimaryButton(stringResource(R.string.done), onClick = onDone)
            PrimaryButton(secondaryTitle, style = ButtonStyle.Outline, onClick = onSecondary)
        }
    }) {
        Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(BSpacing.lg, Alignment.CenterVertically)) {
            SuccessBadge()
            Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                Text(headline, style = bType(BTypography.largeTitle), color = c.textPrimary, textAlign = TextAlign.Center)
                Text(detail, style = bType(BTypography.body), color = c.textSecondary, textAlign = TextAlign.Center)
            }
            SoftCard { rows.forEach { (t, v) -> SummaryLine(t, v) } }
        }
    }
}

// MARK: Add money

@Composable
fun AddMoneyFlow(model: AddMoneyModel, onClose: () -> Unit) {
    val s by model.state.collectAsState()
    val balances by model.balances.collectAsState()
    val c = BTheme.colors
    val bar: @Composable () -> Unit = { WalletTopBar(onClose) }
    when (s.phase) {
        WalletPhase.Processing -> ScreenScaffold(topBar = bar) {
            WalletProcessing(
                stringResource(if (s.method == TopUpMethod.Bank) R.string.waiting_for_your_bank else R.string.authorising_your_card),
                stringResource(R.string.this_takes_a_few_seconds_please_stay_on),
            )
        }
        WalletPhase.Done -> {
            val r = s.receipt ?: return
            WalletSuccess(
                stringResource(R.string.added, r.credited.formatted()),
                stringResource(R.string.your_balance_is_now, r.credited.currency, r.balance.formatted()),
                listOf(
                    stringResource(R.string.paid_by) to stringResource(if (r.method == TopUpMethod.Bank) R.string.bank_transfer else R.string.card),
                    stringResource(R.string.reference) to r.reference.take(8).uppercase(),
                ),
                stringResource(R.string.add_more), model::addMore, onClose, bar,
            )
        }
        WalletPhase.Editing -> ScreenScaffold(topBar = bar, footer = {
            Column(verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
                NumberPad(model::digit, model::delete, keySize = 42.dp, onDecimal = model::decimal, style = PadStyle.Plain)
                val q = s.quote
                PrimaryButton(if (q == null) stringResource(R.string.add_money) else stringResource(R.string.add_2, q.credited.formatted()), enabled = s.canSubmit) { model.submit() }
            }
        }) {
            Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(BSpacing.md)) {
                Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                    Text(stringResource(R.string.add_money), style = bType(BTypography.callout), color = c.textSecondary)
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                        AmountText(symbolOf(s.currency), s.entry.display(), s.entry.text.isEmpty(), Modifier.weight(1f))
                        CurrencyChip(s.currency, Currency.entries, { cur -> balances[cur]?.takeIf { it > 0 }?.let { "${cur.code} · ${cur.money(it).formatted()}" } ?: cur.code }, model::selectCurrency)
                    }
                    when (val l = s.limit) {
                        TopUpLimit.None -> Text(stringResource(R.string.add_between_and_at_a_time, s.currency.money(TopUp.minimum(s.currency)).formatted(), s.currency.money(TopUp.maximum(s.currency)).formatted()), style = bType(BTypography.caption), color = c.textSecondary)
                        is TopUpLimit.TooSmall -> Text(stringResource(R.string.the_minimum_is, l.minimum.formatted()), style = bType(BTypography.callout), color = c.danger)
                        is TopUpLimit.TooLarge -> Text(stringResource(R.string.you_can_add_up_to_at_a_time, l.maximum.formatted()), style = bType(BTypography.callout), color = c.danger)
                    }
                }
                // Most top-ups are a round number: one tap instead of five.
                Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                    s.currency.presets.forEach { preset ->
                        val selected = s.entry.text == preset.toString()
                        Box(
                            Modifier.weight(1f).heightIn(min = 40.dp).clip(CircleShape).background(if (selected) c.ink else c.surface).pressable({ model.setAmount(preset) }, Role.Button)
                                .semantics { this.contentDescription = s.currency.money(preset * 100L).formatted() },
                            contentAlignment = Alignment.Center,
                        ) { Text(java.text.NumberFormat.getIntegerInstance().format(preset), style = bType(BTypography.callout, FontWeight.SemiBold).copy(fontFeatureSettings = "tnum"), color = if (selected) c.onInk else c.textPrimary, maxLines = 1) }
                    }
                }
                // One grouped list, not two tall cards: the choice reads as a choice.
                Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(c.surface)) {
                    TopUpMethod.entries.forEachIndexed { i, m ->
                        MethodRow(m, s.currency, selected = s.method == m) { model.selectMethod(m) }
                        if (i < TopUpMethod.entries.lastIndex) Box(Modifier.padding(start = 64.dp).fillMaxWidth().height(1.dp).background(c.separator))
                    }
                }
                val q = s.quote
                if (q != null && s.limit == TopUpLimit.None) SoftCard {
                    SummaryLine(stringResource(R.string.fee), if (q.fee.minorUnits == 0L) stringResource(R.string.free) else q.fee.formatted(), tint = if (q.fee.minorUnits == 0L) c.success else null)
                    Hairline()
                    SummaryLine(stringResource(R.string.you_pay), q.pay.formatted(), emphasized = true)
                    SummaryLine(stringResource(R.string.new_balance), s.currency.money((balances[s.currency] ?: 0) + q.credited.minorUnits).formatted())
                }
                if (s.failed) Text(stringResource(R.string.that_didn_t_go_through_and_you_haven_t_b), style = bType(BTypography.callout), color = c.danger)
            }
        }
    }
}

@Composable
private fun MethodRow(method: TopUpMethod, currency: Currency, selected: Boolean, onClick: () -> Unit) {
    val c = BTheme.colors
    val title = when (method) {
        TopUpMethod.Bank -> stringResource(if (currency == Currency.EUR) R.string.bank_transfer_sepa_instant else R.string.bank_transfer)
        TopUpMethod.Card -> stringResource(R.string.debit_or_credit_card)
    }
    val detail = if (method == TopUpMethod.Bank) stringResource(R.string.free_usually_within_seconds) else stringResource(R.string.card_fee_instant, *arrayOf<Any>()) // formatted so %% reads as %
    Row(
        Modifier.fillMaxWidth().heightIn(min = 64.dp).pressable(onClick, Role.RadioButton).padding(horizontal = BSpacing.sm)
            .semantics(mergeDescendants = true) { this.selected = selected },
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm),
    ) {
        Box(
            Modifier.size(40.dp).clip(CircleShape).background(if (selected) BGradient.accent(c) else androidx.compose.ui.graphics.Brush.linearGradient(listOf(c.accent.copy(alpha = 0.12f), c.accent.copy(alpha = 0.12f)))),
            contentAlignment = Alignment.Center,
        ) { Ph(if (method == TopUpMethod.Bank) PhIcon.shieldCheck else PhIcon.creditCard, if (selected) PhWeight.Fill else PhWeight.Regular, 20.dp, if (selected) c.onAccent else c.accent) }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(title, style = bType(BTypography.headline), color = c.textPrimary)
            Text(detail, style = bType(BTypography.caption), color = c.textSecondary)
        }
        SelectionMark(selected)
    }
}

// MARK: Convert

@Composable
fun ConvertFlow(model: ConvertModel, onClose: () -> Unit) {
    val s by model.state.collectAsState()
    val balances by model.balances.collectAsState()
    val c = BTheme.colors
    val bar: @Composable () -> Unit = { WalletTopBar(onClose) }
    when (s.phase) {
        WalletPhase.Processing -> ScreenScaffold(topBar = bar) { WalletProcessing(stringResource(R.string.converting), stringResource(R.string.locking_in_your_rate_this_takes_a_moment)) }
        WalletPhase.Done -> {
            val (cv, ref) = s.receipt ?: return
            WalletSuccess(
                stringResource(R.string.added, cv.to.formatted()),
                stringResource(R.string.was_converted_to, cv.from.formatted(), cv.to.currency),
                listOf(
                    stringResource(R.string.rate) to "1 ${cv.from.currency} = ${cv.rate.rateText()} ${cv.to.currency}",
                    stringResource(R.string.fee) to cv.fee.formatted(),
                    stringResource(R.string.reference) to ref.take(8).uppercase(),
                ),
                stringResource(R.string.convert_more), model::convertMore, onClose, bar,
            )
        }
        WalletPhase.Editing -> {
            val conversion = model.conversion(s)
            val canSubmit = model.canSubmit(s)
            val held = balances[s.from] ?: 0
            ScreenScaffold(topBar = bar, footer = {
                Column(verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
                    NumberPad(model::digit, model::delete, keySize = 42.dp, onDecimal = model::decimal, style = PadStyle.Plain)
                    PrimaryButton(if (conversion != null && canSubmit) stringResource(R.string.convert_to, conversion.to.formatted()) else stringResource(R.string.convert), enabled = canSubmit) { model.submit() }
                }
            }) {
                Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(BSpacing.md)) {
                    Text(stringResource(R.string.convert), style = bType(BTypography.callout), color = c.textSecondary)
                    // From
                    Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.lg)).background(c.surface).padding(BSpacing.md), verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(stringResource(R.string.you_convert), style = bType(BTypography.callout), color = c.textSecondary, modifier = Modifier.weight(1f))
                            Text(stringResource(R.string.available, s.from.money(held).formatted()), style = bType(BTypography.caption), color = if (model.isOverBalance(s)) c.danger else c.textSecondary)
                        }
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                            AmountText(symbolOf(s.from), s.entry.display(), s.entry.text.isEmpty(), Modifier.weight(1f))
                            CurrencyChip(s.from, model.sources(), { "${it.code} · ${it.money(model.balanceOf(it)).formatted()}" }, model::selectFrom)
                        }
                        if (model.isOverBalance(s)) Text(stringResource(R.string.you_don_t_have_that_much, s.from.code), style = bType(BTypography.caption), color = c.danger)
                        else if (model.isTooSmall(s)) Text(stringResource(R.string.the_minimum_is, s.from.money(s.from.minimumSendMinor).formatted()), style = bType(BTypography.caption), color = c.danger)
                    }
                    // Swap
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Box(Modifier.weight(1f).height(1.dp).background(c.separator))
                        val can = model.canSwap(s)
                        Box(
                            Modifier.size(44.dp).clip(CircleShape).background(c.surface).then(if (can) Modifier.pressable(model::swap, Role.Button) else Modifier)
                                .semantics { this.contentDescription = "Swap" },
                            contentAlignment = Alignment.Center,
                        ) { Ph(PhIcon.arrowUUpLeft, PhWeight.Bold, 18.dp, if (can) c.accent else c.textSecondary.copy(alpha = 0.4f), stringResource(R.string.swap_currencies)) }
                        Box(Modifier.weight(1f).height(1.dp).background(c.separator))
                    }
                    // To
                    Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.lg)).background(c.surface).padding(BSpacing.md), verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                        Text(stringResource(R.string.you_get), style = bType(BTypography.callout), color = c.textSecondary)
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                            Text(
                                (conversion?.to ?: s.to.money(0)).formatted(), style = bType(BTypography.largeTitle).copy(fontFeatureSettings = "tnum"),
                                color = if (conversion == null) c.textSecondary.copy(alpha = 0.4f) else c.accent, maxLines = 1, modifier = Modifier.weight(1f),
                            )
                            CurrencyChip(s.to, model.targets(s), { "${it.code} · ${it.money(model.balanceOf(it)).formatted()}" }, model::selectTo)
                        }
                    }
                    SoftCard {
                        SummaryLine(stringResource(R.string.rate), "1 ${s.from.code} = ${Exchange.rate(s.from, s.to).rateText()} ${s.to.code}")
                        SummaryLine(stringResource(R.string.fee), conversion?.fee?.formatted() ?: "0.5%")
                        Text(stringResource(R.string.mid_market_rate_no_markup_your_rate_is_l), style = bType(BTypography.caption), color = c.textSecondary, modifier = Modifier.fillMaxWidth())
                    }
                    if (s.failed) Text(stringResource(R.string.that_didn_t_go_through_and_nothing_was_c), style = bType(BTypography.callout), color = c.danger)
                }
            }
        }
    }
}

// MARK: Add a currency

/** Starting to hold a currency the wallet doesn't have yet: pick one, then top it up (iOS `AddCurrencySheet`, as a page). */
@Composable
fun AddCurrencyList(held: Set<Currency>, onSelect: (Currency) -> Unit) {
    val c = BTheme.colors
    val available = Currency.entries.filter { it !in held }
    Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(c.surface)) {
        available.forEachIndexed { i, cur ->
            Row(Modifier.fillMaxWidth().heightIn(min = BSize.row).pressable({ onSelect(cur) }, Role.Button).padding(horizontal = BSpacing.md), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
                FlagIcon(cur.region, 28.dp)
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(cur.code, style = bType(BTypography.headline), color = c.textPrimary)
                    Text(java.util.Currency.getInstance(cur.code).getDisplayName(), style = bType(BTypography.caption), color = c.textSecondary)
                }
                Ph(PhIcon.caretRight, PhWeight.Bold, 14.dp, c.textSecondary)
            }
            if (i < available.lastIndex) Box(Modifier.padding(start = BSpacing.md + 28.dp + BSpacing.sm).fillMaxWidth().height(1.dp).background(c.separator))
        }
    }
}
