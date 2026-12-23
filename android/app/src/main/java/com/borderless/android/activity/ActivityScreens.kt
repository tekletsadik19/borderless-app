package com.borderless.android.activity

import android.content.Intent
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.dp
import com.borderless.android.R
import com.borderless.android.design.BFlow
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
import com.borderless.android.design.StatusPill
import com.borderless.android.design.bType
import com.borderless.android.design.pressable
import com.borderless.android.home.Money
import com.borderless.android.home.TransferItem
import com.borderless.android.home.TransferTone
import com.borderless.android.wallet.TopUpMethod
import com.borderless.android.wallet.WalletEntry
import com.borderless.android.wallet.WalletEntryKind
import com.borderless.android.wallet.WalletRepository
import java.time.LocalDateTime
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

@Composable
private fun toneColor(tone: TransferTone) = when (tone) { TransferTone.Done -> BTheme.colors.success; TransferTone.Progress -> BTheme.colors.textPrimary; TransferTone.Failed -> BTheme.colors.danger }

@Composable
private fun toneBackground(tone: TransferTone): Color = when (tone) {
    TransferTone.Done -> BTheme.colors.success.copy(alpha = 0.14f)
    TransferTone.Progress -> BTheme.colors.gold.copy(alpha = 0.28f)
    TransferTone.Failed -> BTheme.colors.danger.copy(alpha = 0.14f)
}

@Composable
fun dayLabel(date: LocalDateTime, now: LocalDateTime = LocalDateTime.now()): String =
    ActivityFormat.day(date, now, LocalConfiguration.current.locales[0], stringResource(R.string.today), stringResource(R.string.yesterday))

/** The full history: a summary, wallet movements, then transfers by month (iOS `ActivityView`). */
@Composable
fun ActivityFlow(transfers: List<TransferItem>, wallet: WalletRepository, onOpen: (TransferItem) -> Unit, onDismiss: () -> Unit) {
    val c = BTheme.colors
    val entries by wallet.entries.collectAsState()
    val locale = LocalConfiguration.current.locales[0]
    val now = remember { LocalDateTime.now() }
    val thisMonth = stringResource(R.string.this_month)
    val (sent, received) = remember(transfers) { ActivityFormat.summary(transfers, now) }
    BFlow(onDismiss) { close ->
        Box(Modifier.fillMaxSize().background(c.background), contentAlignment = Alignment.TopCenter) {
            Column(
                Modifier.fillMaxSize().widthIn(max = 600.dp).statusBarsPadding().navigationBarsPadding().verticalScroll(rememberScrollState()).padding(BSpacing.lg),
                verticalArrangement = Arrangement.spacedBy(BSpacing.lg),
            ) {
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    Text(stringResource(R.string.activity), style = bType(BTypography.largeTitle), color = c.textPrimary, modifier = Modifier.weight(1f))
                    CircleButton(PhIcon.x, stringResource(R.string.close), close)
                }
                Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(c.surface).padding(vertical = BSpacing.sm).semantics(mergeDescendants = true) {}, verticalAlignment = Alignment.CenterVertically) {
                    Stat(stringResource(R.string.sent_this_month), sent.compact(locale), Modifier.weight(1f))
                    Box(Modifier.width(1.dp).height(36.dp).background(c.separator))
                    Stat(stringResource(R.string.family_received), received.compact(locale), Modifier.weight(1f))
                }
                if (entries.isNotEmpty()) Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xxs)) {
                    Text(stringResource(R.string.wallet), style = bType(BTypography.callout, FontWeight.SemiBold), color = c.textSecondary)
                    entries.forEach { WalletRow(it, now) }
                }
                ActivityFormat.grouped(transfers, now, locale, thisMonth).forEach { (title, items) ->
                    Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xxs)) {
                        Text(title, style = bType(BTypography.callout, FontWeight.SemiBold), color = c.textSecondary)
                        items.forEach { TransferRow(it, now) { onOpen(it) } }
                    }
                }
            }
        }
    }
}

@Composable
private fun CircleButton(icon: PhIcon, description: String, onClick: () -> Unit) {
    val c = BTheme.colors
    Box(Modifier.size(BSize.avatar).clip(CircleShape).background(c.surface).pressable(onClick, Role.Button), contentAlignment = Alignment.Center) {
        Ph(icon, PhWeight.Bold, 18.dp, c.textPrimary, description)
    }
}

@Composable
private fun Stat(title: String, value: String, modifier: Modifier) {
    val c = BTheme.colors
    Column(modifier, horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(BSpacing.xxs)) {
        Text(value, style = bType(BTypography.title).copy(fontFeatureSettings = "tnum"), color = c.textPrimary, maxLines = 1)
        Text(title, style = bType(BTypography.caption), color = c.textSecondary)
    }
}

@Composable
private fun TransferRow(t: TransferItem, now: LocalDateTime, onTap: () -> Unit) {
    val c = BTheme.colors
    val locale = LocalConfiguration.current.locales[0]
    val failed = t.tone == TransferTone.Failed
    Row(
        Modifier.fillMaxWidth().heightIn(min = BSize.row).pressable(onTap, Role.Button).semantics(mergeDescendants = true) {},
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm),
    ) {
        Box(Modifier.size(44.dp).clip(CircleShape).background(c.surface), contentAlignment = Alignment.Center) {
            Text(ActivityFormat.initials(t.recipientName), style = bType(BTypography.headline), color = if (failed) c.danger else c.accent)
        }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Text(t.recipientName, style = bType(BTypography.headline), color = c.textPrimary, maxLines = 1)
            Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                Text(stringResource(t.statusRes), style = bType(BTypography.caption, FontWeight.SemiBold), color = toneColor(t.tone))
                Text("·", style = bType(BTypography.caption), color = c.textSecondary)
                Text(dayLabel(t.createdAt, now), style = bType(BTypography.caption), color = c.textSecondary)
            }
        }
        Column(horizontalAlignment = Alignment.End, verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Text(
                t.receive.compact(locale), style = bType(BTypography.headline).copy(fontFeatureSettings = "tnum"),
                color = if (failed) c.textSecondary else c.textPrimary, textDecoration = if (failed) TextDecoration.LineThrough else null,
            )
            Text(t.send.compact(locale), style = bType(BTypography.caption).copy(fontFeatureSettings = "tnum"), color = c.textSecondary)
        }
    }
}

/** A top-up, conversion or Savings move: money moving in the wallet, not a transfer (iOS `WalletEntryRow`). */
@Composable
private fun WalletRow(e: WalletEntry, now: LocalDateTime) {
    val c = BTheme.colors
    val locale = LocalConfiguration.current.locales[0]
    val kind = e.kind
    val inbound = !(kind is WalletEntryKind.Conversion || (kind is WalletEntryKind.Savings && kind.deposited))
    val icon = when (kind) {
        is WalletEntryKind.TopUp -> if (kind.method == TopUpMethod.Bank) PhIcon.shieldCheck else PhIcon.creditCard
        is WalletEntryKind.Conversion -> PhIcon.globe
        WalletEntryKind.Refund -> PhIcon.arrowUUpLeft
        is WalletEntryKind.Savings -> PhIcon.piggyBank
    }
    val title = when (kind) {
        is WalletEntryKind.TopUp -> if (kind.method == TopUpMethod.Bank) stringResource(R.string.added_by_bank_transfer) else stringResource(R.string.added_by_card)
        is WalletEntryKind.Conversion -> stringResource(R.string.converted, e.money.formatted(locale))
        WalletEntryKind.Refund -> stringResource(R.string.refund_to_your_balance)
        is WalletEntryKind.Savings -> if (kind.deposited) stringResource(R.string.moved_to_savings) else stringResource(R.string.withdrawn_from_savings)
    }
    val amount = when (kind) {
        is WalletEntryKind.Conversion -> kind.to.formatted(locale)
        is WalletEntryKind.Savings -> (if (kind.deposited) "-" else "+") + e.money.formatted(locale)
        else -> "+" + e.money.formatted(locale)
    }
    Row(Modifier.fillMaxWidth().heightIn(min = BSize.row).semantics(mergeDescendants = true) {}, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
        Box(Modifier.size(44.dp).clip(CircleShape).background(c.surface), contentAlignment = Alignment.Center) { Ph(icon, PhWeight.Regular, 20.dp, c.accent) }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Text(title, style = bType(BTypography.headline), color = c.textPrimary, maxLines = 2)
            Text(dayLabel(e.date, now), style = bType(BTypography.caption), color = c.textSecondary)
        }
        Text(amount, style = bType(BTypography.headline).copy(fontFeatureSettings = "tnum"), color = if (inbound) c.success else c.textPrimary)
    }
}

/** The receipt for one transfer: what left, what arrived, when, and what a sender wants next (iOS `TransferDetailView`). */
@Composable
fun TransferReceipt(t: TransferItem, onSendAgain: () -> Unit, onTalk: () -> Unit, onReport: () -> Unit, onDismiss: () -> Unit, onRepeat: (() -> Unit)? = null) {
    val c = BTheme.colors
    val locale = LocalConfiguration.current.locales[0]
    val context = LocalContext.current
    val date = remember(locale) { DateTimeFormatter.ofLocalizedDateTime(FormatStyle.LONG, FormatStyle.SHORT).withLocale(locale) }
    val share = stringResource(R.string.borderless_receipt_sent_to_reference, t.send.formatted(locale), t.receive.formatted(locale), t.recipientName, t.reference)
    val rows = buildList {
        add(stringResource(R.string.you_sent) to t.send.formatted(locale))
        add(stringResource(R.string.they_received) to t.receive.formatted(locale))
        t.purpose?.let { add(stringResource(R.string.purpose) to stringResource(it.title)) }
        add(stringResource(R.string.date) to t.createdAt.format(date))
        add(stringResource(R.string.reference) to t.reference)
    }
    BFlow(onDismiss) { close ->
        Box(Modifier.fillMaxSize().background(c.background), contentAlignment = Alignment.TopCenter) {
            Column(Modifier.fillMaxSize().widthIn(max = 600.dp).statusBarsPadding().navigationBarsPadding().padding(BSpacing.lg), verticalArrangement = Arrangement.spacedBy(BSpacing.lg)) {
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    CircleButton(PhIcon.paperPlaneTilt, stringResource(R.string.share_receipt)) {
                        context.startActivity(Intent.createChooser(Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, share), null))
                    }
                    Box(Modifier.weight(1f))
                    CircleButton(PhIcon.x, stringResource(R.string.close), close)
                }
                Column(Modifier.weight(1f).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(BSpacing.lg)) {
                    Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                        Box(Modifier.size(72.dp).clip(CircleShape).background(c.surface), contentAlignment = Alignment.Center) {
                            Text(ActivityFormat.initials(t.recipientName), style = bType(BTypography.title), color = c.accent)
                        }
                        Text(t.recipientName, style = bType(BTypography.headline), color = c.textSecondary)
                        Text(t.receive.formatted(locale), style = bType(BTypography.display).copy(fontFeatureSettings = "tnum"), color = c.textPrimary, maxLines = 1)
                        StatusPill(stringResource(t.statusRes), toneColor(t.tone), toneBackground(t.tone))
                    }
                    Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(c.surface).padding(horizontal = BSpacing.md)) {
                        rows.forEachIndexed { i, (title, value) ->
                            Row(Modifier.fillMaxWidth().heightIn(min = 48.dp).semantics(mergeDescendants = true) {}, verticalAlignment = Alignment.CenterVertically) {
                                Text(title, style = bType(BTypography.callout), color = c.textSecondary, modifier = Modifier.weight(1f).padding(end = BSpacing.sm))
                                Text(value, style = bType(BTypography.callout).copy(fontFeatureSettings = "tnum"), color = c.textPrimary, textAlign = androidx.compose.ui.text.style.TextAlign.End)
                            }
                            if (i != rows.lastIndex) Box(Modifier.fillMaxWidth().height(1.dp).background(c.separator))
                        }
                    }
                    if (t.refunded) Text(stringResource(R.string.the_payout_didn_t_go_through_so_your_mon), style = bType(BTypography.callout), color = c.textSecondary, textAlign = androidx.compose.ui.text.style.TextAlign.Center, modifier = Modifier.fillMaxWidth())
                }
                Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs), horizontalAlignment = Alignment.CenterHorizontally) {
                    PrimaryButton(stringResource(R.string.send_again), icon = PhIcon.paperPlaneTilt) { close(); onSendAgain() }
                    if (onRepeat != null && t.tone == TransferTone.Done && !t.refunded) PrimaryButton(stringResource(R.string.repeat_this_transfer), style = ButtonStyle.Outline, icon = PhIcon.clock) { close(); onRepeat() }
                    PrimaryButton(stringResource(R.string.talk_to_a_person), style = ButtonStyle.Outline) { onTalk() }
                    Box(Modifier.heightIn(min = 44.dp).pressable({ onReport() }, Role.Button), contentAlignment = Alignment.Center) {
                        Text(stringResource(R.string.report_a_problem), style = bType(BTypography.callout), color = c.textSecondary)
                    }
                }
            }
        }
    }
}
