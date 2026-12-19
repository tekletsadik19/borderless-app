package com.borderless.android.rates

import androidx.compose.foundation.Canvas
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
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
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
import com.borderless.android.design.bType
import com.borderless.android.design.pressable
import com.borderless.android.services.ServiceDivider
import com.borderless.android.services.ServiceEmpty
import com.borderless.android.services.ServiceGroup
import com.borderless.android.services.ServicePage
import java.text.NumberFormat
import java.util.Locale

private fun oneDecimal(v: Double, locale: Locale): String =
    NumberFormat.getNumberInstance(locale).apply { minimumFractionDigits = 1; maximumFractionDigits = 1 }.format(v)

/** Rate alerts: set a target, get told when it hits (iOS `RateAlertsView`). */
@Composable
fun RateAlertsFlow(repo: RateAlertsRepository, onDismiss: () -> Unit) {
    val scope = rememberCoroutineScope()
    val model = remember { RateAlertsModel(repo, scope).also { it.load() } }
    val s by model.state.collectAsState()
    val c = BTheme.colors
    val locale = LocalConfiguration.current.locales[0]
    BFlow(onDismiss) { close ->
        ServicePage(
            title = stringResource(R.string.rate_alerts), subtitle = stringResource(R.string.set_a_target_and_we_ll_tell_you_when_the), onBack = close,
            footer = if (s.phase == RatesPhase.Loaded) ({ PrimaryButton(stringResource(R.string.set_a_new_alert), icon = PhIcon.bellRinging) { model.startCreate() } }) else null,
        ) {
            when (s.phase) {
                RatesPhase.Loading -> Box(Modifier.fillMaxWidth().heightIn(min = 240.dp), contentAlignment = Alignment.Center) { Spinner() }
                RatesPhase.Failed -> Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
                    ServiceEmpty(PhIcon.warningCircle, stringResource(R.string.couldn_t_load_rate_alerts), stringResource(R.string.check_your_connection_and_try_again))
                    Box(Modifier.heightIn(min = 44.dp).pressable({ model.load() }), contentAlignment = Alignment.Center) {
                        Text(stringResource(R.string.try_again), style = bType(BTypography.headline), color = c.accent)
                    }
                }
                RatesPhase.Loaded -> {
                    RateCard(s, locale)
                    Column(verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
                        Text(stringResource(R.string.your_alerts), style = bType(BTypography.headline), color = c.textPrimary)
                        if (s.alerts.isEmpty()) ServiceEmpty(PhIcon.bellRinging, stringResource(R.string.no_alerts_yet), stringResource(R.string.set_a_target_rate_and_we_ll_let_you_know))
                        else ServiceGroup {
                            s.alerts.forEachIndexed { i, alert ->
                                AlertRow(alert, locale, onEdit = { model.startEdit(alert) }, onDelete = { model.delete(alert) })
                                if (i < s.alerts.lastIndex) ServiceDivider(64.dp)
                            }
                        }
                    }
                }
            }
        }
    }
    if (s.creating) BFlow({ model.cancelEdit() }) { close -> EditAlertPage(model, s, locale, close) }
}

@Composable
private fun RateCard(s: RateAlertsState, locale: Locale) {
    val c = BTheme.colors
    Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.lg)).background(c.surface).padding(BSpacing.md), verticalArrangement = Arrangement.spacedBy(BSpacing.md)) {
        Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            Text(stringResource(R.string.current_rate), style = bType(BTypography.callout), color = c.textSecondary)
            Row(verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(BSpacing.xs), modifier = Modifier.semantics(mergeDescendants = true) {}) {
                Text(stringResource(R.string.n_1_eur), style = bType(BTypography.headline), color = c.textSecondary, modifier = Modifier.padding(bottom = 6.dp))
                Text(oneDecimal(s.currentRate, locale), style = bType(BTypography.display).copy(fontFeatureSettings = "tnum"), color = c.textPrimary)
                Text("ETB", style = bType(BTypography.headline), color = c.textSecondary, modifier = Modifier.padding(bottom = 6.dp))
            }
        }
        s.history?.let { h ->
            Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                Sparkline(h)
                Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xxs)) {
                    Text(stringResource(R.string.n_30_days), style = bType(BTypography.caption, FontWeight.SemiBold), color = c.textSecondary, modifier = Modifier.weight(1f))
                    Text(stringResource(R.string.low, oneDecimal(h.low, locale)), style = bType(BTypography.caption), color = c.textSecondary)
                    Text("·", style = bType(BTypography.caption), color = c.textSecondary)
                    Text(stringResource(R.string.high, oneDecimal(h.high, locale)), style = bType(BTypography.caption), color = c.textSecondary)
                }
            }
        }
    }
}

@Composable
private fun Sparkline(h: RateHistory) {
    val accent = BTheme.colors.accent
    Canvas(Modifier.fillMaxWidth().height(110.dp)) {
        if (h.points.size < 2) return@Canvas
        val span = (h.high - h.low).coerceAtLeast(0.0001)
        fun pt(i: Int, v: Double) = Offset(size.width * i / (h.points.size - 1), (size.height * (1 - (v - h.low) / span)).toFloat().coerceIn(2f, size.height - 2f))
        val line = Path().apply { h.points.forEachIndexed { i, v -> val p = pt(i, v); if (i == 0) moveTo(p.x, p.y) else lineTo(p.x, p.y) } }
        val area = Path().apply { addPath(line); lineTo(size.width, size.height); lineTo(0f, size.height); close() }
        drawPath(area, Brush.verticalGradient(listOf(accent.copy(alpha = 0.22f), accent.copy(alpha = 0f))))
        drawPath(line, accent, style = Stroke(2.5.dp.toPx(), cap = StrokeCap.Round, join = StrokeJoin.Round))
    }
}

@Composable
private fun AlertRow(alert: RateAlert, locale: Locale, onEdit: () -> Unit, onDelete: () -> Unit) {
    val c = BTheme.colors
    val tint = if (alert.triggered) c.success else if (alert.active) c.accent else c.textSecondary
    var menu by remember { mutableStateOf(false) }
    Row(
        Modifier.fillMaxWidth().heightIn(min = 68.dp).padding(horizontal = BSpacing.sm).semantics(mergeDescendants = true) {},
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm),
    ) {
        Box(Modifier.size(40.dp).clip(CircleShape).background(tint.copy(alpha = 0.12f)), contentAlignment = Alignment.Center) {
            Ph(if (alert.active) PhIcon.bellRinging else PhIcon.bellSlash, if (alert.active) PhWeight.Fill else PhWeight.Regular, 18.dp, tint)
        }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(alert.pairLabel, style = bType(BTypography.headline), color = c.textPrimary)
            Text(stringResource(R.string.target, oneDecimal(alert.targetRate, locale)), style = bType(BTypography.callout), color = c.textSecondary)
        }
        if (alert.triggered) Box(Modifier.heightIn(min = 24.dp).clip(CircleShape).background(c.success.copy(alpha = 0.14f)).padding(horizontal = BSpacing.xs), contentAlignment = Alignment.Center) {
            Text(stringResource(R.string.reached), style = bType(BTypography.caption, FontWeight.SemiBold), color = c.success)
        }
        Box {
            Box(Modifier.size(44.dp).pressable({ menu = true }), contentAlignment = Alignment.Center) { Ph(PhIcon.dotsThree, PhWeight.Bold, 18.dp, c.textSecondary, stringResource(R.string.alert_options)) }
            DropdownMenu(menu, { menu = false }) {
                DropdownMenuItem({ Text(stringResource(R.string.edit)) }, onClick = { menu = false; onEdit() })
                DropdownMenuItem({ Text(stringResource(R.string.delete)) }, onClick = { menu = false; onDelete() })
            }
        }
    }
}

@Composable
private fun EditAlertPage(model: RateAlertsModel, s: RateAlertsState, locale: Locale, onClose: () -> Unit) {
    val c = BTheme.colors
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { focus.requestFocus() }
    val editing = s.editing != null
    ServicePage(
        title = if (editing) stringResource(R.string.edit_alert) else stringResource(R.string.new_rate_alert), subtitle = stringResource(R.string.alert_me_when_the_rate_reaches), onBack = { model.cancelEdit(); onClose() },
        footer = { PrimaryButton(if (editing) stringResource(R.string.update_alert) else stringResource(R.string.set_alert), icon = PhIcon.bellRinging, enabled = s.canSave) { model.save() } },
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            Row(verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(stringResource(R.string.n_1_eur), style = bType(BTypography.title, FontWeight.Normal), color = c.textSecondary, modifier = Modifier.padding(bottom = 6.dp))
                Box(Modifier.weight(1f, fill = false)) {
                    if (s.targetText.isEmpty()) Text("170", style = bType(BTypography.display).copy(fontFeatureSettings = "tnum"), color = c.textSecondary.copy(alpha = 0.4f))
                    BasicTextField(
                        s.targetText, { model.setTarget(it.filter { ch -> ch.isDigit() || ch == '.' || ch == ',' }.take(8)) }, singleLine = true, cursorBrush = SolidColor(c.accent),
                        textStyle = bType(BTypography.display).copy(color = c.textPrimary, fontFeatureSettings = "tnum"),
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
                        modifier = Modifier.focusRequester(focus).widthIn2(),
                    )
                }
                Text("ETB", style = bType(BTypography.title, FontWeight.Normal), color = c.textSecondary, modifier = Modifier.padding(bottom = 6.dp))
            }
            val target = s.parsedTarget
            if (target != null && s.currentRate > 0) {
                val delta = target - s.currentRate
                Text(
                    stringResource(if (delta >= 0) R.string.above_today_s_rate else R.string.below_today_s_rate, oneDecimal(kotlin.math.abs(delta), locale)),
                    style = bType(BTypography.callout), color = c.textSecondary,
                )
            } else Text(stringResource(R.string.today_s_rate_is, oneDecimal(s.currentRate, locale)), style = bType(BTypography.callout), color = c.textSecondary)
        }
        Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            listOf(1, 2, 5).forEach { step ->
                Box(
                    Modifier.weight(1f).heightIn(min = 40.dp).clip(CircleShape).background(c.surface)
                        .pressable({ model.setTarget(String.format(Locale.US, "%.1f", s.currentRate + step)) }),
                    contentAlignment = Alignment.Center,
                ) { Text("+$step", style = bType(BTypography.callout, FontWeight.SemiBold).copy(fontFeatureSettings = "tnum"), color = c.textPrimary) }
            }
        }
        if (s.saveFailed) Text(stringResource(R.string.something_went_wrong_check_your_connecti), style = bType(BTypography.callout), color = c.danger)
        Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs), verticalAlignment = Alignment.Top) {
            Box(Modifier.padding(top = 2.dp)) { Ph(PhIcon.bellRinging, PhWeight.Regular, 14.dp, c.textSecondary) }
            Text(stringResource(R.string.we_ll_send_a_notification_when_the_rate), style = bType(BTypography.caption), color = c.textSecondary)
        }
    }
}

private fun Modifier.widthIn2(): Modifier = this.then(Modifier.widthIn(min = 120.dp))
