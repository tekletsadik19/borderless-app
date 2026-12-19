package com.borderless.android.split

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.borderless.android.R
import com.borderless.android.design.BFlow
import com.borderless.android.design.BRadius
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.Ph
import com.borderless.android.design.PhIcon
import com.borderless.android.design.PhWeight
import com.borderless.android.design.PrimaryButton
import com.borderless.android.design.Spinner
import com.borderless.android.design.StatusPill
import com.borderless.android.design.SuccessBadge
import com.borderless.android.design.bType
import com.borderless.android.design.pressable
import com.borderless.android.send.Recipient
import com.borderless.android.send.SelectionMark
import com.borderless.android.services.ServiceAmountField
import com.borderless.android.services.ServiceChip
import com.borderless.android.services.ServiceDivider
import com.borderless.android.services.ServiceEmpty
import com.borderless.android.services.ServiceGroup
import com.borderless.android.services.ServicePage
import com.borderless.android.services.ServiceTile
import com.borderless.android.wallet.WalletRepository

/** Split a send: one amount, several people, one confirmation (iOS `SplitView`). */
@Composable
fun SplitFlow(repo: SplitRepository, wallet: WalletRepository, recipients: List<Recipient>, frozen: Boolean, onDismiss: () -> Unit) {
    val scope = rememberCoroutineScope()
    val model = remember { SplitModel(repo, wallet, recipients, scope) }
    val s by model.state.collectAsState()
    val balances by wallet.balances.collectAsState()
    val locale = LocalConfiguration.current.locales[0]
    BFlow(onDismiss) { close ->
        when (s.phase) {
            SplitPhase.Setup -> Setup(model, s, frozen, close)
            SplitPhase.Review -> Review(model, model.plan(s), (balances[com.borderless.android.wallet.Currency.EUR] ?: 0) >= model.plan(s).total.minorUnits, locale)
            SplitPhase.Sending -> Column(Modifier.fillMaxSize().background(BTheme.colors.background), verticalArrangement = Arrangement.spacedBy(BSpacing.md, Alignment.CenterVertically), horizontalAlignment = Alignment.CenterHorizontally) {
                Spinner()
                Text(stringResource(R.string.sending), style = bType(BTypography.headline), color = BTheme.colors.textPrimary)
                Text(stringResource(R.string.please_stay_on_this_screen), style = bType(BTypography.callout), color = BTheme.colors.textSecondary)
            }
            SplitPhase.Done -> Done(s.outcome!!, locale, close)
            SplitPhase.Failed -> ServicePage(stringResource(R.string.nothing_was_sent), onBack = model::back, subtitle = stringResource(R.string.something_went_wrong_before_any_money_le), backIcon = PhIcon.caretLeft, footer = { PrimaryButton(stringResource(R.string.back), onClick = model::back) }) {
                ServiceEmpty(PhIcon.warningCircle, stringResource(R.string.your_money_is_safe), stringResource(R.string.nothing_left_your_balance))
            }
        }
    }
}

@Composable
private fun Setup(model: SplitModel, s: SplitState, frozen: Boolean, close: () -> Unit) {
    val c = BTheme.colors
    ServicePage(
        stringResource(R.string.split_a_send), onBack = close, subtitle = stringResource(R.string.send_one_amount_to_more_than_one_person),
        footer = {
            Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs), horizontalAlignment = Alignment.CenterHorizontally) {
                if (frozen) Text(stringResource(R.string.your_account_is_frozen), style = bType(BTypography.caption), color = c.danger)
                else if (s.selected.size < 2) Text(stringResource(R.string.choose_at_least_two_people), style = bType(BTypography.caption), color = c.textSecondary)
                PrimaryButton(stringResource(R.string.review_split), enabled = !frozen && model.canReview(s), onClick = model::review)
            }
        },
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            ServiceAmountField("€", "0", s.totalText, model::setTotal)
            Text(stringResource(R.string.total_in_euro), style = bType(BTypography.caption), color = c.textSecondary)
        }
        Column(verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
            Text(stringResource(R.string.who), style = bType(BTypography.headline), color = c.textPrimary)
            if (model.recipients.isEmpty()) ServiceEmpty(PhIcon.users, stringResource(R.string.no_recipients_yet_2), stringResource(R.string.add_the_people_you_send_to_then_split_be))
            else ServiceGroup {
                model.recipients.forEachIndexed { i, p -> PersonRow(model, s, p); if (i != model.recipients.lastIndex) ServiceDivider() }
            }
        }
        if (s.selected.size >= 2) Column(verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
            Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                ServiceChip(stringResource(R.string.percent), s.mode == SplitMode.Percent) { model.setMode(SplitMode.Percent) }
                ServiceChip(stringResource(R.string.amount), s.mode == SplitMode.Amount) { model.setMode(SplitMode.Amount) }
            }
            LeftToAssign(model.leftToAssign(s), s.mode)
        }
    }
}

@Composable
private fun PersonRow(model: SplitModel, s: SplitState, p: Recipient) {
    val c = BTheme.colors
    val on = p.id in s.selected
    Row(Modifier.fillMaxWidth().heightIn(min = 68.dp).padding(horizontal = BSpacing.sm), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
        Row(
            Modifier.weight(1f).heightIn(min = 68.dp).pressable({ model.toggle(p) }, Role.Checkbox).semantics { selected = on },
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm),
        ) {
            ServiceTile(p.initials)
            Text(p.displayName, style = bType(BTypography.headline), color = c.textPrimary, maxLines = 1, modifier = Modifier.weight(1f))
            if (!on) SelectionMark(false)
        }
        if (on) Row(
            Modifier.height(40.dp).clip(RoundedCornerShape(BRadius.sm)).background(c.background).padding(horizontal = BSpacing.sm),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            BasicTextField(
                (s.entries[p.id] ?: 0).toString(), { model.setEntry(p.id, it) }, singleLine = true, cursorBrush = SolidColor(c.accent),
                textStyle = bType(BTypography.headline).copy(color = c.textPrimary, textAlign = TextAlign.End, fontFeatureSettings = "tnum"),
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number), modifier = Modifier.width(56.dp),
            )
            Text(if (s.mode == SplitMode.Percent) "%" else "€", style = bType(BTypography.callout), color = c.textSecondary)
        }
    }
}

@Composable
private fun LeftToAssign(left: Int, mode: SplitMode) {
    val c = BTheme.colors
    val unit = if (mode == SplitMode.Percent) "%" else "€"
    val color = when { left == 0 -> c.success; left > 0 -> c.textPrimary; else -> c.danger }
    val icon = when { left == 0 -> PhIcon.check; left > 0 -> PhIcon.clock; else -> PhIcon.warningCircle }
    val weight = if (left > 0) PhWeight.Fill else PhWeight.Bold
    val text = when { left == 0 -> stringResource(R.string.all_assigned); left > 0 -> stringResource(R.string.lld_left_to_assign, left, unit); else -> stringResource(R.string.lld_too_much, -left, unit) }
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        Ph(icon, weight, 12.dp, color)
        Text(text, style = bType(BTypography.callout, FontWeight.SemiBold), color = color)
    }
}

@Composable
private fun Review(model: SplitModel, plan: SplitPlan, enough: Boolean, locale: java.util.Locale) {
    val c = BTheme.colors
    ServicePage(
        stringResource(R.string.review), onBack = model::back, backIcon = PhIcon.caretLeft,
        subtitle = stringResource(R.string.one_rate_is_locked_for_every_share_if_on),
        footer = { PrimaryButton(stringResource(R.string.send_to_lld_people, plan.shares.size), enabled = enough, onClick = model::confirm) },
    ) {
        ServiceGroup {
            plan.shares.forEachIndexed { i, share ->
                Row(Modifier.fillMaxWidth().heightIn(min = 68.dp).padding(horizontal = BSpacing.sm).semantics(mergeDescendants = true) {}, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
                    ServiceTile(initials(share.recipientName))
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        Text(share.recipientName, style = bType(BTypography.headline), color = c.textPrimary, maxLines = 1)
                        Text(stringResource(R.string.you_send_fee, share.send.formatted(locale), share.fee.formatted(locale)), style = bType(BTypography.caption), color = c.textSecondary, maxLines = 1)
                    }
                    Text(share.receive.formatted(locale), style = bType(BTypography.headline).copy(fontFeatureSettings = "tnum"), color = c.textPrimary)
                }
                if (i != plan.shares.lastIndex) ServiceDivider()
            }
        }
        Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(c.surface).padding(BSpacing.md), verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
            Line(stringResource(R.string.you_send), plan.total.formatted(locale))
            Line(stringResource(R.string.total_fees), plan.totalFee.formatted(locale))
            Box(Modifier.fillMaxWidth().height(1.dp).background(c.separator))
            Line(stringResource(R.string.they_receive), plan.totalReceive.formatted(locale), emphasized = true)
            Line(stringResource(R.string.paid_from), if (enough) stringResource(R.string.your_euro_balance) else stringResource(R.string.your_euro_balance_not_enough), tint = if (enough) null else c.danger)
        }
    }
}

private fun initials(name: String) = name.split(' ').take(2).mapNotNull { it.firstOrNull() }.joinToString("").uppercase()

@Composable
private fun Line(title: String, value: String, emphasized: Boolean = false, tint: Color? = null) {
    val c = BTheme.colors
    val token = if (emphasized) BTypography.headline else BTypography.callout
    Row(Modifier.fillMaxWidth().semantics(mergeDescendants = true) {}, verticalAlignment = Alignment.CenterVertically) {
        Text(title, style = bType(token), color = if (emphasized) c.textPrimary else c.textSecondary, modifier = Modifier.weight(1f).padding(end = BSpacing.sm))
        Text(value, style = bType(token).copy(fontFeatureSettings = "tnum"), color = tint ?: c.textPrimary, textAlign = TextAlign.End)
    }
}

@Composable
private fun Done(outcome: SplitOutcome, locale: java.util.Locale, close: () -> Unit) {
    val c = BTheme.colors
    val allSent = outcome.failedCount == 0
    ServicePage(
        title = if (allSent) stringResource(R.string.all_sent) else stringResource(R.string.lld_of_lld_sent, outcome.results.size - outcome.failedCount, outcome.results.size),
        subtitle = if (allSent) stringResource(R.string.everyone_s_share_is_on_its_way) else stringResource(R.string.was_returned_to_your_balance_for_the_sha, outcome.refunded.formatted(locale)),
        onBack = close, footer = { PrimaryButton(stringResource(R.string.done), onClick = close) },
    ) {
        if (allSent) Box(Modifier.fillMaxWidth().padding(vertical = BSpacing.xs), contentAlignment = Alignment.Center) { SuccessBadge(72.dp) }
        ServiceGroup {
            outcome.results.forEachIndexed { i, r ->
                Row(Modifier.fillMaxWidth().heightIn(min = 68.dp).padding(horizontal = BSpacing.sm).semantics(mergeDescendants = true) {}, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
                    ServiceTile(initials(r.share.recipientName))
                    Text(r.share.recipientName, style = bType(BTypography.headline), color = c.textPrimary, modifier = Modifier.weight(1f))
                    if (r.failed) StatusPill(stringResource(R.string.refunded), c.danger, c.danger.copy(alpha = 0.12f)) else StatusPill(stringResource(R.string.delivered), c.success, c.success.copy(alpha = 0.12f))
                }
                if (i != outcome.results.lastIndex) ServiceDivider()
            }
        }
    }
}
