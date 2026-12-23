package com.borderless.android.recurring

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import kotlinx.coroutines.launch
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.borderless.android.R
import com.borderless.android.design.BDialog
import com.borderless.android.design.BFlow
import com.borderless.android.design.BRadius
import com.borderless.android.design.BSize
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.Ph
import com.borderless.android.design.PhIcon
import com.borderless.android.design.PhWeight
import com.borderless.android.design.PrimaryButton
import com.borderless.android.design.bType
import com.borderless.android.design.pressable
import com.borderless.android.home.Money
import com.borderless.android.send.Recipient
import com.borderless.android.send.SelectionMark
import com.borderless.android.services.ServiceAmountField
import com.borderless.android.services.ServiceCard
import com.borderless.android.services.ServiceChip
import com.borderless.android.services.ServiceDivider
import com.borderless.android.services.ServiceEmpty
import com.borderless.android.services.ServiceGroup
import com.borderless.android.services.ServicePage
import com.borderless.android.services.ServiceStepper
import com.borderless.android.services.ServiceTile
import com.borderless.android.wallet.Currency
import java.time.DayOfWeek
import java.time.format.DateTimeFormatter
import java.time.format.TextStyle
import java.util.Locale
import kotlin.math.roundToLong

private fun weekdayName(weekday: Int, locale: Locale): String = DayOfWeek.of(((weekday + 5) % 7) + 1).getDisplayName(TextStyle.FULL, locale)

@Composable
private fun frequencyTitle(f: RecurringFrequency): String {
    val locale = LocalConfiguration.current.locales[0]
    return when (f) {
        is RecurringFrequency.Weekly -> stringResource(R.string.every, weekdayName(f.weekday, locale))
        is RecurringFrequency.Monthly -> stringResource(R.string.monthly_on_the, java.text.NumberFormat.getIntegerInstance(locale).format(f.day))
    }
}

/** Standing transfers: what will run next, and the controls to skip, pause, change or stop each one (iOS `RecurringView`). */
@Composable
fun RecurringFlow(repo: RecurringRepository, recipients: List<Recipient>, prefill: RecurringPrefill? = null, onDismiss: () -> Unit) {
    val scope = rememberCoroutineScope()
    val model = remember { RecurringModel(repo, scope).also { it.load() } }
    val s by model.state.collectAsState()
    // Coming from a receipt, the editor opens straight away with that transfer filled in.
    var creating by rememberSaveable { mutableStateOf(prefill != null) }
    var editingId by rememberSaveable { mutableStateOf<String?>(null) }
    var cancellingId by rememberSaveable { mutableStateOf<String?>(null) }
    val locale = LocalConfiguration.current.locales[0]
    val c = BTheme.colors

    BFlow(onDismiss) { close ->
        ServicePage(
            title = stringResource(R.string.recurring),
            subtitle = stringResource(R.string.send_the_same_amount_on_a_schedule_the_r),
            onBack = close,
            footer = { PrimaryButton(stringResource(R.string.new_recurring_transfer), icon = PhIcon.clock) { creating = true } },
        ) {
            if (s.failed) Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs), verticalAlignment = Alignment.CenterVertically) {
                Ph(PhIcon.warningCircle, PhWeight.Bold, 16.dp, c.danger)
                Text(stringResource(R.string.we_couldn_t_load_your_schedules_pull_dow), style = bType(BTypography.callout), color = c.danger)
            }
            if (s.schedules.isEmpty() && !s.loading) ServiceEmpty(PhIcon.clock, stringResource(R.string.nothing_scheduled_yet), stringResource(R.string.rent_school_fees_or_a_monthly_gift_set_i))
            else s.schedules.forEach { schedule ->
                ScheduleCard(schedule, locale,
                    onSkip = { model.skipNext(schedule) }, onTogglePause = { model.setPaused(schedule, schedule.status == ScheduleStatus.Active) },
                    onEdit = { editingId = schedule.id }, onStop = { cancellingId = schedule.id })
            }
        }
    }
    if (creating) BFlow({ creating = false }) { close ->
        RecurringEditor(recipients, close, prefill) { recipient, amount, frequency, key -> model.create(recipient.id, recipient.displayName, amount, frequency, key) }
    }
    s.schedules.firstOrNull { it.id == editingId }?.let { schedule ->
        BFlow({ editingId = null }) { close -> RecurringFrequencyPage(schedule.frequency, close) { model.update(schedule, it) } }
    }
    s.schedules.firstOrNull { it.id == cancellingId }?.let { schedule ->
        BDialog(
            stringResource(R.string.stop_this_schedule), stringResource(R.string.a_transfer_that_is_already_on_its_way_is), stringResource(R.string.stop_schedule),
            onDismiss = { cancellingId = null }, destructive = true, dismissLabel = stringResource(R.string.keep_it),
        ) { cancellingId = null; model.cancel(schedule) }
    }
}

@Composable
private fun ScheduleCard(s: RecurringSchedule, locale: Locale, onSkip: () -> Unit, onTogglePause: () -> Unit, onEdit: () -> Unit, onStop: () -> Unit) {
    val c = BTheme.colors
    val paused = s.status == ScheduleStatus.Paused
    val initials = s.recipientName.split(' ').take(2).mapNotNull { it.firstOrNull() }.joinToString("").uppercase()
    ServiceCard {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
            ServiceTile(initials)
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(s.recipientName, style = bType(BTypography.headline), color = c.textPrimary, maxLines = 1)
                Text(frequencyTitle(s.frequency), style = bType(BTypography.caption), color = c.textSecondary)
            }
            Column(horizontalAlignment = Alignment.End, verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Text(s.amount.formatted(locale), style = bType(BTypography.headline).copy(fontFeatureSettings = "tnum"), color = c.textPrimary)
                val tone = if (paused) c.textSecondary else c.success
                Box(Modifier.heightIn(min = 22.dp).clip(CircleShape).background(tone.copy(alpha = 0.12f)).padding(horizontal = BSpacing.xs), contentAlignment = Alignment.Center) {
                    Text(if (paused) stringResource(R.string.paused) else stringResource(R.string.active), style = bType(BTypography.caption, FontWeight.SemiBold), color = tone)
                }
            }
        }
        Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs), verticalAlignment = Alignment.Top) {
            Box(Modifier.padding(top = 2.dp)) { Ph(if (paused) PhIcon.clock else PhIcon.paperPlaneTilt, PhWeight.Fill, 14.dp, c.textSecondary) }
            if (paused) Text(stringResource(R.string.paused_nothing_will_be_sent_until_you_re), style = bType(BTypography.callout), color = c.textPrimary)
            else Text(
                stringResource(R.string.next_about_at_today_s_rate, s.nextRun.format(DateTimeFormatter.ofPattern("EEEE d MMMM", locale)), s.estimate.compact(locale)),
                style = bType(BTypography.callout), color = c.textSecondary,
            )
        }
        Box(Modifier.fillMaxWidth().heightIn(min = 1.dp).background(c.separator))
        Row {
            if (s.status == ScheduleStatus.Active) CardAction(stringResource(R.string.skip_next), PhIcon.caretRight, c.textPrimary, onSkip)
            CardAction(if (paused) stringResource(R.string.resume) else stringResource(R.string.pause), if (paused) PhIcon.paperPlaneTilt else PhIcon.clock, c.textPrimary, onTogglePause)
            CardAction(stringResource(R.string.edit), PhIcon.gear, c.textPrimary, onEdit)
            CardAction(stringResource(R.string.stop), PhIcon.x, c.danger, onStop)
        }
    }
}

@Composable
private fun androidx.compose.foundation.layout.RowScope.CardAction(title: String, icon: PhIcon, tint: androidx.compose.ui.graphics.Color, onClick: () -> Unit) {
    Column(Modifier.weight(1f).heightIn(min = 48.dp).pressable(onClick), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center) {
        Ph(icon, PhWeight.Bold, 16.dp, tint)
        Text(title, style = bType(BTypography.caption, FontWeight.SemiBold), color = tint, maxLines = 1)
    }
}

/** How often: monthly on a day, or weekly on a weekday (iOS `RecurringFrequencyPage`). */
@Composable
fun RecurringFrequencyPage(current: RecurringFrequency, onClose: () -> Unit, onSave: (RecurringFrequency) -> Unit) {
    val c = BTheme.colors
    val locale = LocalConfiguration.current.locales[0]
    var monthly by rememberSaveable { mutableStateOf(current is RecurringFrequency.Monthly) }
    var weekday by rememberSaveable { mutableStateOf((current as? RecurringFrequency.Weekly)?.weekday ?: 2) }
    var day by rememberSaveable { mutableStateOf((current as? RecurringFrequency.Monthly)?.day ?: 1) }
    val frequency = if (monthly) RecurringFrequency.Monthly(day) else RecurringFrequency.Weekly(weekday)
    ServicePage(title = stringResource(R.string.how_often), subtitle = frequencyTitle(frequency), onBack = onClose, footer = { PrimaryButton(stringResource(R.string.save)) { onSave(frequency); onClose() } }) {
        Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            ServiceChip(stringResource(R.string.monthly), monthly) { monthly = true }
            ServiceChip(stringResource(R.string.weekly), !monthly) { monthly = false }
        }
        if (monthly) Column(
            Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(c.surface).padding(BSpacing.md), verticalArrangement = Arrangement.spacedBy(BSpacing.sm),
        ) {
            ServiceStepper(stringResource(R.string.on_day, java.text.NumberFormat.getIntegerInstance(locale).format(day)), day, 1..28) { day = it }
            Text(stringResource(R.string.days_after_the_28th_are_left_out_so_ever), style = bType(BTypography.caption), color = c.textSecondary)
        } else ServiceGroup {
            (1..7).forEach { index ->
                Row(
                    Modifier.fillMaxWidth().heightIn(min = 52.dp).pressable({ weekday = index }).padding(horizontal = BSpacing.md),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(weekdayName(index, locale), style = bType(BTypography.headline), color = c.textPrimary, modifier = Modifier.weight(1f))
                    SelectionMark(weekday == index)
                }
                if (index < 7) ServiceDivider(BSpacing.md)
            }
        }
    }
}

/** Create a schedule: who, how much, how often. Shows an estimate, never a promise (iOS `RecurringEditorView`). */
@Composable
private fun RecurringEditor(recipients: List<Recipient>, onClose: () -> Unit, prefill: RecurringPrefill?, onCreate: suspend (Recipient, Money, RecurringFrequency, String) -> Boolean) {
    val c = BTheme.colors
    val locale = LocalConfiguration.current.locales[0]
    val scope = rememberCoroutineScope()
    var recipientId by rememberSaveable { mutableStateOf(prefill?.let { p -> recipients.firstOrNull { it.displayName == p.recipientName }?.id }) }
    var amountText by rememberSaveable { mutableStateOf(prefill?.euros?.toString() ?: "") }
    var frequency by remember { mutableStateOf<RecurringFrequency>(RecurringFrequency.Monthly(1)) }
    var picking by rememberSaveable { mutableStateOf(false) }
    var saving by remember { mutableStateOf(false) }
    var failed by remember { mutableStateOf(false) }
    val key = remember { java.util.UUID.randomUUID().toString() }
    val recipient = recipients.firstOrNull { it.id == recipientId }
    val whole = amountText.toLongOrNull()?.takeIf { it > 0 }
    ServicePage(
        title = stringResource(R.string.new_recurring_transfer), subtitle = stringResource(R.string.set_it_once_change_or_stop_it_anytime), onBack = onClose,
        footer = {
            PrimaryButton(stringResource(R.string.start_schedule), enabled = recipient != null && whole != null && !saving, loading = saving) {
                val r = recipient ?: return@PrimaryButton; val w = whole ?: return@PrimaryButton
                saving = true
                scope.launch2 {
                    val ok = onCreate(r, Money.eur(w * 100), frequency, key)
                    saving = false
                    if (ok) onClose() else failed = true
                }
            }
        },
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
            Text(stringResource(R.string.to_label), style = bType(BTypography.callout), color = c.textSecondary)
            Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(BSpacing.md)) {
                recipients.forEach { p ->
                    val selected = recipientId == p.id
                    Column(
                        Modifier.pressable({ recipientId = p.id }).padding(4.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(BSpacing.xs),
                    ) {
                        Box(Modifier.then(if (selected) Modifier.border(2.5.dp, c.accent, CircleShape).padding(4.dp) else Modifier.padding(4.dp))) { ServiceTile(p.initials, 56.dp) }
                        Text(p.displayName, style = bType(BTypography.caption, if (selected) FontWeight.SemiBold else FontWeight.Normal), color = c.textPrimary, maxLines = 1, textAlign = androidx.compose.ui.text.style.TextAlign.Center, modifier = Modifier.width(68.dp))
                    }
                }
            }
        }
        Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            ServiceAmountField("€", "0", amountText, { amountText = it })
            Text(stringResource(R.string.amount_in_euro), style = bType(BTypography.caption), color = c.textSecondary)
        }
        Row(
            Modifier.fillMaxWidth().heightIn(min = BSize.row).clip(RoundedCornerShape(BRadius.md)).background(c.surface).pressable({ picking = true }).padding(horizontal = BSpacing.md),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.xs),
        ) {
            Text(stringResource(R.string.repeats), style = bType(BTypography.callout), color = c.textSecondary, modifier = Modifier.weight(1f))
            Text(frequencyTitle(frequency), style = bType(BTypography.headline), color = c.textPrimary)
            Ph(PhIcon.caretRight, PhWeight.Bold, 12.dp, c.textSecondary.copy(alpha = 0.6f))
        }
        whole?.let { w ->
            val estimate = Money.etb((w * 100 * Currency.EUR.etbRate).roundToLong())
            Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs), verticalAlignment = Alignment.Top) {
                Box(Modifier.padding(top = 2.dp)) { Ph(PhIcon.globe, PhWeight.Bold, 14.dp, c.textSecondary) }
                Text(stringResource(R.string.about_at_today_s_rate_the_real_rate_is_s, estimate.compact(locale)), style = bType(BTypography.callout), color = c.textSecondary)
            }
        }
        if (failed) Text(stringResource(R.string.we_couldn_t_save_it_try_again), style = bType(BTypography.callout), color = c.danger)
    }
    if (picking) BFlow({ picking = false }) { close -> RecurringFrequencyPage(frequency, close) { frequency = it } }
}

private fun kotlinx.coroutines.CoroutineScope.launch2(block: suspend () -> Unit) { this.launch { block() } }
