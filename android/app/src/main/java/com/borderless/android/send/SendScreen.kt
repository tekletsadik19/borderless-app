package com.borderless.android.send

import com.borderless.android.R
import com.borderless.android.design.PadStyle
import androidx.compose.ui.res.stringResource
import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.border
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
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.borderless.android.design.BGradient
import com.borderless.android.design.BRadius
import com.borderless.android.design.BSize
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.ButtonStyle
import com.borderless.android.design.FlagIcon
import com.borderless.android.design.NumberPad
import com.borderless.android.design.Ph
import com.borderless.android.design.PhIcon
import com.borderless.android.design.PhWeight
import com.borderless.android.design.PrimaryButton
import com.borderless.android.design.ScreenScaffold
import com.borderless.android.design.bType
import com.borderless.android.design.masked
import com.borderless.android.design.pressable
import com.borderless.android.home.Money
import java.text.NumberFormat
import java.util.Locale
import kotlinx.coroutines.delay

/** amount -> recipient -> review -> tracking, one back stack, slide between steps. */
@Composable
fun SendFlow(mvi: SendMvi, onDone: () -> Unit) {
    val state by mvi.state.collectAsState()
    val send = mvi::send
    BackHandler(enabled = state.step == SendStep.Recipients || state.step == SendStep.Review) { send(SendAction.Back) }
    AnimatedContent(
        targetState = state.step,
        transitionSpec = {
            val forward = targetState.ordinal > initialState.ordinal
            (slideInHorizontally(tween(260)) { if (forward) it / 4 else -it / 4 } + fadeIn(tween(220))) togetherWith
                (slideOutHorizontally(tween(260)) { if (forward) -it / 4 else it / 4 } + fadeOut(tween(160)))
        },
        label = "send-step",
    ) { step ->
        when (step) {
            SendStep.Amount -> AmountStep(state, send)
            SendStep.Recipients -> RecipientsStep(state, send)
            SendStep.Review -> ReviewStep(state, send)
            SendStep.Tracking -> TrackingStep(state, send, onDone)
        }
    }
}

// MARK: Amount

@Composable
private fun AmountStep(s: SendState, send: (SendAction) -> Unit) {
    val c = BTheme.colors
    ScreenScaffold(footer = {
        Column(verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
            NumberPad(
                onDigit = { send(SendAction.Digit(it)) }, onDelete = { send(SendAction.Delete) },
                onDecimal = { send(SendAction.Decimal) }, keySize = 54.dp, style = PadStyle.Plain,
            )
            PrimaryButton(stringResource(R.string.continue_action), enabled = s.canContinueFromAmount) { send(SendAction.ContinueFromAmount) }
        }
    }) {
        Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(BSpacing.md)) {
            Spacer(Modifier.height(BSpacing.sm))
            Text(stringResource(R.string.you_send), style = bType(BTypography.callout), color = c.textSecondary)
            Row(verticalAlignment = Alignment.CenterVertically) {
                val tint = if (s.amountText.isEmpty()) c.textSecondary.copy(alpha = 0.4f) else c.textPrimary
                Text(Money.symbols[s.currency] ?: s.currency, style = bType(BTypography.largeTitle), color = tint, modifier = Modifier.padding(end = 6.dp, bottom = 14.dp))
                Text(displayAmount(s.amountText), style = bType(BTypography.amount), color = tint, maxLines = 1, modifier = Modifier.weight(1f))
                Row(
                    Modifier.heightIn(min = 40.dp).clip(CircleShape).background(c.surface).padding(horizontal = BSpacing.sm),
                    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.xxs),
                ) {
                    FlagIcon("EU", 24.dp)
                    Text(s.currency, style = bType(BTypography.headline), color = c.textPrimary)
                }
            }
            QuoteCard(s)
            FundingNote(s)
            ErrorBanner(s.error)
        }
    }
}

private fun displayAmount(text: String): String {
    if (text.isEmpty()) return "0"
    val parts = text.split('.')
    val integer = NumberFormat.getIntegerInstance(Locale.getDefault()).format(parts[0].toLongOrNull() ?: 0)
    return if (parts.size == 2) integer + java.text.DecimalFormatSymbols.getInstance().decimalSeparator + parts[1] else integer
}

@Composable
private fun QuoteCard(s: SendState) {
    val c = BTheme.colors
    val q = s.quote
    when {
        q != null && q.send == s.sendMoney -> Card {
            DetailRow(stringResource(R.string.fee), q.fee.formatted())
            DetailRow(stringResource(R.string.exchange_rate), rateText(q))
            Box(Modifier.fillMaxWidth().height(1.dp).background(c.separator))
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Text(stringResource(R.string.they_receive), style = bType(BTypography.headline), color = c.textPrimary, modifier = Modifier.weight(1f))
                FlagIcon("ET", 22.dp)
                Text(q.receive.formatted(), style = bType(BTypography.headline), color = c.textPrimary, modifier = Modifier.padding(start = BSpacing.xs))
            }
        }
        s.isQuoting -> Card {
            Row(Modifier.fillMaxWidth().heightIn(min = 64.dp), horizontalArrangement = Arrangement.Center, verticalAlignment = Alignment.CenterVertically) {
                CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp, color = c.accent)
                Text(stringResource(R.string.updating), style = bType(BTypography.callout), color = c.textSecondary, modifier = Modifier.padding(start = BSpacing.xs))
            }
        }
        s.error == null -> Text(stringResource(R.string.enter_an_amount_to_see_exactly_what_arri), style = bType(BTypography.callout), color = c.textSecondary)
    }
}

private fun rateText(q: Quote) = "1 ${q.send.currency} = ${"%,.2f".format(q.rate)} ${q.receive.currency}"

/** Says how this transfer is paid, or why it can't be yet. */
@Composable
private fun FundingNote(s: SendState) {
    if (s.sendMinor == null) return
    val c = BTheme.colors
    val ok = s.canFund
    val balance = Money(s.balanceMinor, s.currency).formatted()
    val text = if (ok) stringResource(R.string.paid_from_your_balance, s.currency, balance)
    else stringResource(R.string.not_enough_you_have, s.currency, balance)
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
        Ph(if (ok) PhIcon.check else PhIcon.warningCircle, PhWeight.Fill, 16.dp, if (ok) c.textSecondary else c.danger)
        Text(text, style = bType(BTypography.callout), color = if (ok) c.textSecondary else c.danger)
    }
}

// MARK: Recipients

@Composable
private fun RecipientsStep(s: SendState, send: (SendAction) -> Unit) {
    val c = BTheme.colors
    ScreenScaffold(onBack = { send(SendAction.Back) }, title = stringResource(R.string.who_are_you_sending_to)) {
        Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(BSpacing.md)) {
            SummaryPill(s)
            when {
                s.isLoadingRecipients -> Column(verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) { repeat(4) { SkeletonRow() } }
                s.recipients.isEmpty() -> Text(stringResource(R.string.no_recipients_yet), style = bType(BTypography.callout), color = c.textSecondary)
                else -> Column {
                    Text(stringResource(R.string.all_recipients), style = bType(BTypography.callout, FontWeight.SemiBold), color = c.textSecondary, modifier = Modifier.padding(bottom = BSpacing.xs))
                    Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(c.surface)) {
                        s.recipients.forEachIndexed { i, r ->
                            RecipientRow(r, busy = s.isBusy && s.selected?.id == r.id) { send(SendAction.Select(r)) }
                            if (i != s.recipients.lastIndex) Box(Modifier.padding(start = 68.dp).fillMaxWidth().height(1.dp).background(c.separator))
                        }
                    }
                }
            }
            ErrorBanner(s.error)
        }
    }
}

@Composable
private fun SummaryPill(s: SendState) {
    val c = BTheme.colors
    val q = s.lockedQuote ?: s.quote ?: return
    Row(
        Modifier.heightIn(min = 32.dp).clip(CircleShape).background(c.surface).padding(horizontal = BSpacing.sm),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.xs),
    ) {
        Text(q.send.formatted(), style = bType(BTypography.callout, FontWeight.SemiBold), color = c.textPrimary)
        Ph(PhIcon.caretRight, PhWeight.Bold, 10.dp, c.textSecondary)
        FlagIcon("ET", 16.dp)
        Text(q.receive.formatted(), style = bType(BTypography.callout, FontWeight.SemiBold), color = c.textPrimary)
    }
}

@Composable
private fun Avatar(r: Recipient, size: androidx.compose.ui.unit.Dp = 48.dp) {
    val c = BTheme.colors
    Box(Modifier.size(size).clip(CircleShape).background(c.background).border(1.dp, c.separator, CircleShape), contentAlignment = Alignment.Center) {
        Text(r.initials, style = bType(BTypography.headline), color = c.accent)
    }
}

@Composable
private fun RecipientRow(r: Recipient, busy: Boolean, onClick: () -> Unit) {
    val c = BTheme.colors
    Row(
        Modifier.fillMaxWidth().heightIn(min = BSize.row).pressable(onClick).padding(horizontal = BSpacing.sm),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm),
    ) {
        Avatar(r)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Text(r.displayName, style = bType(BTypography.headline), color = c.textPrimary, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text("${r.resolvedName} · ${r.maskedAccount}".masked(), style = bType(BTypography.caption), color = c.textSecondary, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        if (busy) CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp, color = c.accent)
        else Ph(PhIcon.caretRight, PhWeight.Bold, 12.dp, c.textSecondary.copy(alpha = 0.6f))
    }
}

@Composable
private fun SkeletonRow() {
    val c = BTheme.colors
    Row(Modifier.fillMaxWidth().heightIn(min = BSize.row), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
        Box(Modifier.size(48.dp).clip(CircleShape).background(c.surface))
        Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            Box(Modifier.width(120.dp).height(14.dp).clip(RoundedCornerShape(5.dp)).background(c.surface))
            Box(Modifier.width(200.dp).height(10.dp).clip(RoundedCornerShape(4.dp)).background(c.surface))
        }
    }
}

// MARK: Review

@Composable
private fun ReviewStep(s: SendState, send: (SendAction) -> Unit) {
    val c = BTheme.colors
    val q = s.lockedQuote
    val r = s.selected
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(s.lockedAtMillis) { while (true) { now = System.currentTimeMillis(); delay(1000) } }
    val remaining = s.lockRemainingSeconds(now)
    ScreenScaffold(
        onBack = { send(SendAction.Back) }, title = stringResource(R.string.review_your_transfer),
        footer = {
            PrimaryButton(if (s.isBusy) stringResource(R.string.sending) else stringResource(R.string.send_amount, q?.send?.formatted() ?: ""), enabled = remaining > 0 && s.canConfirm && !s.isBusy) { send(SendAction.Confirm) }
        },
    ) {
        if (q == null || r == null) return@ScreenScaffold
        Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(BSpacing.md)) {
            Column(Modifier.fillMaxWidth().padding(vertical = BSpacing.xs), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                Avatar(r, 56.dp)
                Text(stringResource(R.string.receives, r.displayName), style = bType(BTypography.callout), color = c.textSecondary)
                Text(q.receive.formatted(), style = bType(BTypography.display), color = c.textPrimary, maxLines = 1)
            }
            if (s.riskReasons.isNotEmpty()) RiskCard(s, r, send)
            Card {
                DetailRow(stringResource(R.string.you_send), q.send.formatted(), emphasized = true)
                DetailRow(stringResource(R.string.fee), q.fee.formatted())
                DetailRow(stringResource(R.string.amount_converted), Money(q.send.minorUnits - q.fee.minorUnits, q.send.currency).formatted())
                DetailRow(stringResource(R.string.exchange_rate), rateText(q))
            }
            Card {
                DetailRow("To", "${r.resolvedName} · ${r.maskedAccount}")
                PurposeRow(s.purpose) { send(SendAction.PurposeSelected(it)) }
                DetailRow(stringResource(R.string.paying_with), stringResource(R.string.your_balance))
            }
            if (s.riskReasons.isEmpty()) {
                Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                    Ph(PhIcon.shieldCheck, PhWeight.Fill, 16.dp, c.textSecondary)
                    Text(stringResource(R.string.only_send_to_people_you_know_and_trust), style = bType(BTypography.caption), color = c.textSecondary)
                }
            }
            LockBanner(remaining)
            ErrorBanner(s.error)
        }
    }
}

@Composable
private fun PurposeRow(purpose: TransferPurpose?, onPick: (TransferPurpose) -> Unit) {
    val c = BTheme.colors
    var open by remember { mutableStateOf(false) }
    Box {
        Row(Modifier.fillMaxWidth().heightIn(min = 32.dp).pressable({ open = true }, Role.DropdownList), verticalAlignment = Alignment.CenterVertically) {
            Text(stringResource(R.string.why_are_you_sending), style = bType(BTypography.callout), color = c.textSecondary, modifier = Modifier.weight(1f))
            if (purpose != null) Text(stringResource(purpose.title), style = bType(BTypography.callout), color = c.textPrimary)
            else Text(stringResource(R.string.choose), style = bType(BTypography.callout, FontWeight.SemiBold), color = c.accent)
            Spacer(Modifier.width(BSpacing.xxs))
            Ph(PhIcon.caretDown, PhWeight.Bold, 10.dp, if (purpose == null) c.accent else c.textSecondary, null)
        }
        DropdownMenu(open, { open = false }, containerColor = c.background, shadowElevation = 8.dp, tonalElevation = 0.dp) {
            TransferPurpose.entries.forEach { p ->
                DropdownMenuItem(text = { Text(stringResource(p.title), style = bType(BTypography.body), color = c.textPrimary) }, onClick = { open = false; onPick(p) })
            }
        }
    }
}

@Composable
private fun RiskCard(s: SendState, r: Recipient, send: (SendAction) -> Unit) {
    val c = BTheme.colors
    val shape = RoundedCornerShape(BRadius.md)
    Column(
        Modifier.fillMaxWidth().clip(shape).background(c.gold.copy(alpha = 0.16f)).border(1.dp, c.gold.copy(alpha = 0.6f), shape).padding(BSpacing.md),
        verticalArrangement = Arrangement.spacedBy(BSpacing.sm),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            Ph(PhIcon.warningCircle, PhWeight.Fill, 20.dp, c.gold)
            Text(stringResource(R.string.take_a_moment_before_you_send), style = bType(BTypography.headline), color = c.textPrimary)
        }
        s.riskReasons.forEach {
            Text(
                when (it) {
                    SendState.Risk.FirstTime -> stringResource(R.string.this_is_your_first_transfer_to_only_send, r.displayName)
                    SendState.Risk.Large -> stringResource(R.string.this_is_a_large_transfer_once_it_s_paid)
                },
                style = bType(BTypography.callout), color = c.textSecondary,
            )
        }
        Row(
            Modifier.fillMaxWidth().heightIn(min = 44.dp)
                .pressable({ send(SendAction.AcknowledgeRisk(!s.acknowledgedRisk)) }, Role.Checkbox)
                .semantics { selected = s.acknowledgedRisk },
            horizontalArrangement = Arrangement.spacedBy(BSpacing.xs), verticalAlignment = Alignment.Top,
        ) {
            SelectionMark(s.acknowledgedRisk)
            Text(stringResource(R.string.i_know_this_person_and_i_ve_checked_the), style = bType(BTypography.callout), color = c.textPrimary)
        }
    }
}

@Composable
private fun SelectionMark(selected: Boolean, size: androidx.compose.ui.unit.Dp = 24.dp) {
    val c = BTheme.colors
    if (selected) Ph(PhIcon.checkCircle, PhWeight.Fill, size, c.accent)
    else Box(Modifier.size(size).padding(1.dp).border(1.5.dp, c.textSecondary.copy(alpha = 0.5f), CircleShape))
}

@Composable
private fun LockBanner(remaining: Long) {
    val c = BTheme.colors
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
        Ph(if (remaining == 0L) PhIcon.warning else PhIcon.lock, PhWeight.Fill, 18.dp, if (remaining == 0L) c.danger else c.accent)
        if (remaining == 0L) Text(stringResource(R.string.rate_expired), style = bType(BTypography.callout), color = c.danger)
        else Text(stringResource(R.string.rate_locked_for_d_02d).format(remaining / 60, remaining % 60), style = bType(BTypography.callout), color = c.textSecondary)
    }
}

// MARK: Tracking

@Composable
private fun TrackingStep(s: SendState, send: (SendAction) -> Unit, onDone: () -> Unit) {
    val c = BTheme.colors
    val t = s.transfer ?: return
    val terminal = t.status == TransferStatus.Delivered || t.status == TransferStatus.Cancelled || t.status == TransferStatus.Failed
    BackHandler(enabled = true) { if (terminal) onDone() }
    ScreenScaffold(footer = {
        Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            if (t.status.canCancel) PrimaryButton(if (s.isBusy) stringResource(R.string.cancelling) else stringResource(R.string.cancel_transfer), style = ButtonStyle.Outline, enabled = !s.isBusy) { send(SendAction.CancelTransfer) }
            PrimaryButton(stringResource(R.string.done), enabled = true, style = if (t.status.canCancel) ButtonStyle.Secondary else ButtonStyle.Primary) { onDone() }
        }
    }) {
        Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(BSpacing.lg)) {
            Spacer(Modifier.height(BSpacing.sm))
            Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                Text(
                    when (t.status) {
                        TransferStatus.Delivered -> stringResource(R.string.delivered)
                        TransferStatus.Cancelled -> stringResource(R.string.cancelled)
                        TransferStatus.Failed -> stringResource(R.string.couldn_t_complete)
                        else -> stringResource(R.string.on_its_way)
                    },
                    style = bType(BTypography.largeTitle), color = c.textPrimary,
                )
                Text(stringResource(R.string.to, t.send.formatted(), t.recipientName), style = bType(BTypography.body), color = c.textSecondary)
                Text(t.receive.formatted(), style = bType(BTypography.display), color = c.textPrimary, modifier = Modifier.padding(top = BSpacing.xs))
            }
            Timeline(t.status)
            ErrorBanner(s.error)
        }
    }
}

private val steps = listOf(
    TransferStatus.Created to R.string.transfer_created,
    TransferStatus.Paid to R.string.payment_received,
    TransferStatus.Sending to R.string.sent_to_their_account,
    TransferStatus.Delivered to R.string.delivered,
)

@Composable
private fun Timeline(status: TransferStatus) {
    val c = BTheme.colors
    val reached = steps.indexOfFirst { it.first == status }.let { if (status == TransferStatus.Cancelled || status == TransferStatus.Failed) 0 else it }
    Column {
        steps.forEachIndexed { i, (_, labelRes) ->
            val label = stringResource(labelRes)
            val done = i <= reached
            val current = i == reached
            Row(Modifier.semantics(mergeDescendants = true) { contentDescription = "$label, ${if (done) "done" else "pending"}" }, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
                Column(horizontalAlignment = Alignment.CenterHorizontally) {
                    Box(
                        Modifier.size(24.dp).clip(CircleShape).background(if (done) BGradient.accent(c) else androidx.compose.ui.graphics.Brush.linearGradient(listOf(c.surface, c.surface))),
                        contentAlignment = Alignment.Center,
                    ) { if (done) Ph(PhIcon.check, PhWeight.Bold, 14.dp, c.onAccent) }
                    if (i != steps.lastIndex) Box(Modifier.width(2.dp).height(28.dp).background(if (i < reached) c.accent else c.separator))
                }
                Text(
                    label, style = bType(BTypography.headline, if (current) FontWeight.Bold else FontWeight.Medium),
                    color = if (done) c.textPrimary else c.textSecondary, modifier = Modifier.padding(top = 2.dp),
                )
            }
        }
        if (status == TransferStatus.Cancelled) Text(stringResource(R.string.this_transfer_was_cancelled_your_money_s), style = bType(BTypography.callout), color = c.textSecondary, modifier = Modifier.padding(top = BSpacing.md))
    }
}

// MARK: Shared bits

@Composable
private fun Card(content: @Composable () -> Unit) {
    Column(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(BTheme.colors.surface).padding(BSpacing.md),
        verticalArrangement = Arrangement.spacedBy(BSpacing.sm),
    ) { content() }
}

@Composable
private fun DetailRow(title: String, value: String, emphasized: Boolean = false) {
    val c = BTheme.colors
    val token = if (emphasized) BTypography.headline else BTypography.callout
    Row(Modifier.fillMaxWidth()) {
        Text(title, style = bType(token), color = if (emphasized) c.textPrimary else c.textSecondary, modifier = Modifier.padding(end = BSpacing.sm))
        Text(value.masked(), style = bType(token), color = c.textPrimary, textAlign = TextAlign.End, modifier = Modifier.weight(1f))
    }
}

@Composable
private fun ErrorBanner(error: SendError?) {
    if (error == null) return
    val c = BTheme.colors
    val message = when (error) {
        SendError.AmountTooSmall -> stringResource(R.string.the_smallest_amount_you_can_send_is_1_00)
        SendError.QuoteExpired -> stringResource(R.string.that_rate_expired_we_ve_fetched_a_fresh)
        SendError.Network -> stringResource(R.string.we_couldn_t_reach_borderless_check_your)
        SendError.CancelTooLate -> stringResource(R.string.it_s_too_late_to_cancel_the_money_is_alr)
    }
    Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs), verticalAlignment = Alignment.Top) {
        Ph(PhIcon.warningCircle, PhWeight.Fill, 16.dp, c.danger)
        Text(message, style = bType(BTypography.callout), color = c.danger)
    }
}
