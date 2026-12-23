package com.borderless.android.services

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.borderless.android.R
import com.borderless.android.design.BRadius
import com.borderless.android.design.BSize
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.Ph
import com.borderless.android.design.PhIcon
import com.borderless.android.design.PhWeight
import com.borderless.android.design.bType
import com.borderless.android.design.pressable

/**
 * The frame every "more ways to send" page shares: Pay a bill, Family pot, Recurring, Rate alerts, Split, Card and Savings
 * all sit the same way. A close or back button, a large title, content that scrolls, and the one action pinned to the bottom
 * (iOS `ServicePage`). Present it inside a `BFlow`.
 */
@Composable
fun ServicePage(
    title: String,
    onBack: () -> Unit,
    subtitle: String? = null,
    /** [PhIcon.x] closes the whole page; [PhIcon.caretLeft] steps back inside it. */
    backIcon: PhIcon = PhIcon.x,
    footer: (@Composable () -> Unit)? = null,
    content: @Composable ColumnScope.() -> Unit,
) {
    val c = BTheme.colors
    Box(Modifier.fillMaxSize().background(c.background), contentAlignment = Alignment.TopCenter) {
        Column(Modifier.fillMaxSize().widthIn(max = 600.dp).statusBarsPadding().navigationBarsPadding().imePadding()) {
            Row(Modifier.fillMaxWidth().height(BSize.topBar).padding(horizontal = BSpacing.lg), verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.offset(x = (-12).dp).size(44.dp).pressable(onBack, Role.Button), contentAlignment = Alignment.Center) {
                    Ph(backIcon, PhWeight.Bold, 20.dp, c.textPrimary, stringResource(if (backIcon == PhIcon.x) R.string.close else R.string.back))
                }
            }
            Column(
                Modifier.weight(1f).fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = BSpacing.lg).padding(top = BSpacing.xs, bottom = BSpacing.lg),
                verticalArrangement = Arrangement.spacedBy(BSpacing.lg),
            ) {
                Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                    Text(title, style = bType(BTypography.largeTitle), color = c.textPrimary)
                    if (subtitle != null) Text(subtitle, style = bType(BTypography.body), color = c.textSecondary)
                }
                content()
            }
            if (footer != null) Column(Modifier.fillMaxWidth().background(c.background).padding(horizontal = BSpacing.lg).padding(top = BSpacing.sm, bottom = BSpacing.md)) { footer() }
        }
    }
}

/** A labelled text field in the app's input style (iOS `ServiceField`). */
@Composable
fun ServiceField(
    title: String, prompt: String, value: String, onValueChange: (String) -> Unit,
    keyboardType: KeyboardType = KeyboardType.Text, monospaced: Boolean = false, trailing: (@Composable () -> Unit)? = null,
) {
    val c = BTheme.colors
    Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
        Text(title, style = bType(BTypography.callout), color = c.textSecondary)
        Row(
            Modifier.fillMaxWidth().heightIn(min = BSize.field).clip(RoundedCornerShape(BRadius.md)).background(c.surface).padding(horizontal = BSpacing.md),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.xs),
        ) {
            Box(Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
                if (value.isEmpty()) Text(prompt, style = bType(BTypography.body), color = c.textSecondary)
                BasicTextField(
                    value, onValueChange, singleLine = true, cursorBrush = SolidColor(c.accent),
                    textStyle = bType(BTypography.body).let { if (monospaced) it.copy(fontFeatureSettings = "tnum") else it }.copy(color = c.textPrimary),
                    keyboardOptions = KeyboardOptions(keyboardType = keyboardType),
                    modifier = Modifier.fillMaxWidth().semantics { contentDescription = title },
                )
            }
            trailing?.invoke()
        }
    }
}

/** The big number a page is about: a light prefix, then the figure, editable (iOS `ServiceAmountField`). */
@Composable
fun ServiceAmountField(prefix: String, prompt: String, value: String, onValueChange: (String) -> Unit, maxDigits: Int = 5) {
    val c = BTheme.colors
    Row(verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        Text(prefix, style = bType(BTypography.title, FontWeight.Normal), color = if (value.isEmpty()) c.textSecondary.copy(alpha = 0.4f) else c.textSecondary, modifier = Modifier.padding(bottom = 6.dp))
        Box {
            if (value.isEmpty()) Text(prompt, style = bType(BTypography.display).copy(fontFeatureSettings = "tnum"), color = c.textSecondary.copy(alpha = 0.4f))
            BasicTextField(
                value, { onValueChange(it.filter(Char::isDigit).take(maxDigits)) }, singleLine = true, cursorBrush = SolidColor(c.accent),
                textStyle = bType(BTypography.display).copy(color = c.textPrimary, fontFeatureSettings = "tnum"),
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                modifier = Modifier.widthIn(min = 40.dp).semantics { contentDescription = prompt },
            )
        }
    }
}

/** A selectable capsule, ink when chosen (iOS `ServiceChip`). */
@Composable
fun ServiceChip(title: String, selected: Boolean, onClick: () -> Unit) {
    val c = BTheme.colors
    Box(
        Modifier.heightIn(min = 40.dp).clip(CircleShape).background(if (selected) c.ink else c.surface).pressable(onClick, Role.RadioButton)
            .padding(horizontal = BSpacing.md).semantics { this.selected = selected },
        contentAlignment = Alignment.Center,
    ) { Text(title, style = bType(BTypography.callout, FontWeight.SemiBold), color = if (selected) c.onInk else c.textPrimary, maxLines = 1) }
}

/** Initials in a tinted tile: a person or a biller at a glance (iOS `ServiceTile`). */
@Composable
fun ServiceTile(text: String, size: Dp = 44.dp, round: Boolean = true) {
    val c = BTheme.colors
    Box(
        Modifier.size(size).clip(if (round) CircleShape else RoundedCornerShape(12.dp)).background(c.accent.copy(alpha = 0.12f)).semantics { contentDescription = "" },
        contentAlignment = Alignment.Center,
    ) { Text(text, style = bType(if (size > 40.dp) BTypography.headline else BTypography.callout, FontWeight.SemiBold), color = c.accent) }
}

/** Rows in one rounded group with hairlines between them (iOS `ServiceGroup`). */
@Composable
fun ServiceGroup(content: @Composable ColumnScope.() -> Unit) {
    Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(BTheme.colors.surface)) { content() }
}

@Composable
fun ServiceDivider(inset: Dp = 68.dp) {
    Box(Modifier.padding(start = inset).fillMaxWidth().height(1.dp).background(BTheme.colors.separator))
}

/** A calm note in place of an empty list (iOS `ServiceEmpty`). */
@Composable
fun ServiceEmpty(icon: PhIcon, title: String, message: String) {
    val c = BTheme.colors
    Column(
        Modifier.fillMaxWidth().padding(vertical = BSpacing.xl, horizontal = BSpacing.md),
        horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(BSpacing.sm),
    ) {
        Box(Modifier.size(64.dp).clip(CircleShape).background(c.accent.copy(alpha = 0.10f)), contentAlignment = Alignment.Center) { Ph(icon, PhWeight.Regular, 28.dp, c.accent) }
        Text(title, style = bType(BTypography.headline), color = c.textPrimary)
        Text(message, style = bType(BTypography.callout), color = c.textSecondary, textAlign = TextAlign.Center)
    }
}

/** A surface card with a stepper-less rounded body, the common shape of a service row. */
@Composable
fun ServiceCard(modifier: Modifier = Modifier, radius: Dp = BRadius.lg, content: @Composable ColumnScope.() -> Unit) {
    Column(modifier.fillMaxWidth().clip(RoundedCornerShape(radius)).background(BTheme.colors.surface).padding(BSpacing.md), verticalArrangement = Arrangement.spacedBy(BSpacing.md)) { content() }
}

/** The number stepper iOS uses for "day of month": minus, value, plus. */
@Composable
fun ServiceStepper(label: String, value: Int, range: IntRange, onChange: (Int) -> Unit) {
    val c = BTheme.colors
    Row(Modifier.fillMaxWidth().heightIn(min = 44.dp), verticalAlignment = Alignment.CenterVertically) {
        Text(label, style = bType(BTypography.headline), color = c.textPrimary, modifier = Modifier.weight(1f))
        StepButton("–", enabled = value > range.first) { onChange(value - 1) }
        Box(Modifier.size(width = 8.dp, height = 1.dp))
        StepButton("+", enabled = value < range.last) { onChange(value + 1) }
    }
}

@Composable
private fun StepButton(symbol: String, enabled: Boolean, onClick: () -> Unit) {
    val c = BTheme.colors
    Box(
        Modifier.size(44.dp, 36.dp).clip(RoundedCornerShape(8.dp)).background(c.background).border(1.dp, c.separator, RoundedCornerShape(8.dp))
            .let { if (enabled) it.pressable(onClick) else it },
        contentAlignment = Alignment.Center,
    ) { Text(symbol, style = bType(BTypography.title), color = if (enabled) c.textPrimary else c.textSecondary.copy(alpha = 0.4f)) }
}

/** One "title … value" line of a summary card (iOS `SummaryLine`). */
@Composable
fun ServiceSummaryLine(title: String, value: String, emphasized: Boolean = false, tint: androidx.compose.ui.graphics.Color? = null) {
    val c = BTheme.colors
    val token = if (emphasized) BTypography.headline else BTypography.callout
    Row(Modifier.fillMaxWidth().semantics(mergeDescendants = true) {}, verticalAlignment = Alignment.CenterVertically) {
        Text(title, style = bType(token), color = if (emphasized) c.textPrimary else c.textSecondary, modifier = Modifier.weight(1f).padding(end = BSpacing.sm))
        Text(value, style = bType(token).copy(fontFeatureSettings = "tnum"), color = tint ?: c.textPrimary, textAlign = TextAlign.End)
    }
}

/** The soft card that holds summary lines (iOS `.cardStyle()`). */
@Composable
fun ServiceSummaryCard(content: @Composable ColumnScope.() -> Unit) {
    val c = BTheme.colors
    Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(c.surface).padding(BSpacing.md), verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) { content() }
}

@Composable
fun ServiceHairline() { Box(Modifier.fillMaxWidth().height(1.dp).background(BTheme.colors.separator)) }
