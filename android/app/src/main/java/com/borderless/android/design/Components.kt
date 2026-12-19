package com.borderless.android.design

import androidx.compose.ui.res.stringResource
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.core.animateFloat
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.composed
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.scale
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.text.withStyle
import com.borderless.android.R
import kotlin.math.sin

enum class ButtonStyle { Primary, Ink, Secondary, Outline }

/** Full-width pill CTA. Mirrors iOS `PrimaryButton`: gradient fill, 52dp, press-scale. */
@Composable
fun PrimaryButton(
    title: String,
    modifier: Modifier = Modifier,
    style: ButtonStyle = ButtonStyle.Primary,
    enabled: Boolean = true,
    icon: PhIcon? = null,
    loading: Boolean = false,
    onClick: () -> Unit,
) {
    val c = BTheme.colors
    val source = remember { MutableInteractionSource() }
    val pressed by source.collectIsPressedAsState()
    val scale by animateFloatAsState(if (pressed) 0.97f else 1f, tween(120), label = "press")
    val haptic = LocalHapticFeedback.current
    val fg = when {
        !enabled -> c.textSecondary.copy(alpha = 0.7f)
        style == ButtonStyle.Primary -> c.onAccent
        style == ButtonStyle.Ink -> c.onInk
        else -> c.textPrimary
    }
    val fill: Brush = when {
        !enabled -> Brush.linearGradient(listOf(if (style == ButtonStyle.Outline) Color.Transparent else c.separator, if (style == ButtonStyle.Outline) Color.Transparent else c.separator))
        style == ButtonStyle.Primary -> BGradient.accent(c)
        style == ButtonStyle.Ink -> Brush.linearGradient(listOf(c.ink, c.ink))
        style == ButtonStyle.Secondary -> Brush.linearGradient(listOf(c.surface, c.surface))
        else -> Brush.linearGradient(listOf(Color.Transparent, Color.Transparent))
    }
    Box(
        modifier = modifier
            .fillMaxWidth()
            .heightIn(min = BSize.button)
            .scale(scale)
            .clip(CircleShape)
            .background(fill)
            .then(if (style == ButtonStyle.Outline) Modifier.border(BorderStroke(1.5.dp, c.separator), CircleShape) else Modifier)
            .clickable(source, indication = null, enabled = enabled && !loading, role = Role.Button) {
                haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                onClick()
            }
            .padding(horizontal = BSpacing.md),
        contentAlignment = Alignment.Center,
    ) {
        if (loading) Spinner(fg) else Row(verticalAlignment = Alignment.CenterVertically) {
            if (icon != null) { Ph(icon, PhWeight.Fill, 20.dp, fg); Spacer(Modifier.width(BSpacing.xs)) }
            Text(title, style = bType(BTypography.headline), color = fg)
        }
    }
}

/** Quiet text action, e.g. “Back”. */
@Composable
fun BackBar(onBack: () -> Unit) {
    val c = BTheme.colors
    Row(Modifier.fillMaxWidth().height(BSize.topBar), verticalAlignment = Alignment.CenterVertically) {
        Box(
            Modifier.size(40.dp).clip(CircleShape).background(c.surface)
                .clickable(role = Role.Button, onClick = onBack)
                .semantics { contentDescription = "Back" },
            contentAlignment = Alignment.Center,
        ) { Text("‹", style = bType(BTypography.title), color = c.textPrimary, modifier = Modifier.padding(bottom = 3.dp)) }
    }
}

/** The “B” tile, clipped to the same continuous-ish corner as the app icon. */
@Composable
fun BorderlessMark(size: Dp = 40.dp) {
    Image(
        painterResource(R.drawable.app_logo), contentDescription = null,
        modifier = Modifier.size(size).clip(RoundedCornerShape(size * 0.225f)),
    )
}

/** Heading + subtitle, exactly the iOS `ScreenHeading`. */
@Composable
fun ScreenHeading(title: String, subtitle: String? = null) {
    val c = BTheme.colors
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
        Text(title, style = bType(BTypography.largeTitle), color = c.textPrimary)
        if (subtitle != null) Text(subtitle, style = bType(BTypography.body), color = c.textSecondary)
    }
}

/**
 * The one layout every full screen uses: top bar, heading, content, footer
 * pinned to the bottom (rides above the keyboard).
 */
@Composable
fun ScreenScaffold(
    modifier: Modifier = Modifier,
    onBack: (() -> Unit)? = null,
    title: String? = null,
    subtitle: String? = null,
    footer: @Composable () -> Unit = {},
    content: @Composable () -> Unit,
) {
    val c = BTheme.colors
    Box(modifier.fillMaxSize().background(c.background), contentAlignment = Alignment.TopCenter) {
        Column(
            Modifier.fillMaxSize().widthIn(max = 560.dp + BSpacing.lg * 2)
                .statusBarsPadding().navigationBarsPadding().imePadding()
                .padding(horizontal = BSpacing.lg),
        ) {
            if (onBack != null) BackBar(onBack) else Spacer(Modifier.height(BSize.topBar))
            if (title != null) {
                Spacer(Modifier.height(BSpacing.xs))
                ScreenHeading(title, subtitle)
                Spacer(Modifier.height(BSpacing.lg))
            }
            Box(Modifier.weight(1f).fillMaxWidth()) { content() }
            Column(Modifier.padding(top = BSpacing.sm, bottom = BSpacing.md)) { footer() }
        }
    }
}

/** Soft brand glow behind a hero screen: the gradient as atmosphere. */
fun Modifier.brandGlow(c: BColors): Modifier = drawBehind {
    drawRect(
        Brush.radialGradient(
            listOf(c.accentStart.copy(alpha = 0.20f), Color.Transparent),
            center = Offset(size.width, 0f), radius = 420.dp.toPx(),
        ),
    )
}

/** Six code boxes; the owning screen supplies digits. Active box gets the accent ring. */
@Composable
fun OtpBoxes(code: String, length: Int = 6, hasError: Boolean = false, modifier: Modifier = Modifier) {
    val c = BTheme.colors
    Row(modifier.fillMaxWidth().semantics { contentDescription = "${code.length} of $length" }, horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
        repeat(length) { i ->
            val ring = when {
                hasError -> c.danger
                i == minOf(code.length, length - 1) -> c.accent
                else -> Color.Transparent
            }
            Box(
                Modifier.weight(1f).heightIn(min = BSize.field + 4.dp)
                    .clip(RoundedCornerShape(BRadius.md)).background(c.surface)
                    .border(2.dp, ring, RoundedCornerShape(BRadius.md)),
                contentAlignment = Alignment.Center,
            ) { Text(code.getOrNull(i)?.toString() ?: "", style = bType(BTypography.title), color = c.textPrimary) }
        }
    }
}

/** PIN progress dots: outlined, fill with the brand gradient, spring in, shake on error. Never digits. */
@Composable
fun PinDots(filled: Int, length: Int = 6, hasError: Boolean = false) {
    val c = BTheme.colors
    val haptic = LocalHapticFeedback.current
    val shake = remember { Animatable(0f) }
    LaunchedEffect(hasError) {
        if (hasError) {
            haptic.performHapticFeedback(HapticFeedbackType.LongPress)
            shake.snapTo(0f); shake.animateTo(1f, tween(450))
        }
    }
    Row(
        Modifier.graphicsLayer { translationX = 9.dp.toPx() * sin(shake.value * Math.PI.toFloat() * 6f) * if (shake.value in 0.01f..0.99f) 1f else 0f }
            .semantics { contentDescription = "$filled of $length" },
        horizontalArrangement = Arrangement.spacedBy(20.dp),
    ) {
        repeat(length) { i ->
            val on = i < filled
            val s by animateFloatAsState(if (on) 1.12f else 1f, spring(0.55f, Spring.StiffnessMedium), label = "dot")
            Box(
                Modifier.size(16.dp).scale(s).clip(CircleShape)
                    .background(if (!on) Brush.linearGradient(listOf(Color.Transparent, Color.Transparent)) else if (hasError) Brush.linearGradient(listOf(c.danger, c.danger)) else BGradient.accent(c))
                    .border(1.5.dp, if (on) Color.Transparent else if (hasError) c.danger else c.textSecondary.copy(alpha = 0.45f), CircleShape),
            )
        }
    }
}

/** Our own keypad so a PIN never touches the system keyboard (no autocorrect, cache or third-party IME). */
@Composable
fun NumberPad(onDigit: (Int) -> Unit, onDelete: () -> Unit, keySize: Dp = 76.dp, onDecimal: (() -> Unit)? = null, rowSpacing: Dp = 14.dp) {
    val rows = listOf(listOf(1, 2, 3), listOf(4, 5, 6), listOf(7, 8, 9))
    Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(rowSpacing)) {
        rows.forEach { row ->
            Row(horizontalArrangement = Arrangement.spacedBy(22.dp)) { row.forEach { d -> Key(d.toString(), keySize) { onDigit(d) } } }
        }
        Row(horizontalArrangement = Arrangement.spacedBy(22.dp)) {
            if (onDecimal != null) Key(".", keySize, label = stringResource(R.string.decimal_point), onClick = onDecimal) else Spacer(Modifier.size(keySize))
            Key("0", keySize) { onDigit(0) }
            Key("⌫", keySize, label = stringResource(R.string.delete), onClick = onDelete)
        }
    }
}

@Composable
private fun Key(text: String, size: Dp, label: String? = null, onClick: () -> Unit) {
    val c = BTheme.colors
    val source = remember { MutableInteractionSource() }
    val pressed by source.collectIsPressedAsState()
    val scale by animateFloatAsState(if (pressed) 0.92f else 1f, tween(90), label = "key")
    val haptic = LocalHapticFeedback.current
    Box(
        Modifier.size(size).scale(scale).clip(CircleShape)
            .background(if (pressed) c.separator else c.surface)
            .clickable(source, indication = null, role = Role.Button) { haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove); onClick() }
            .semantics { if (label != null) contentDescription = label },
        contentAlignment = Alignment.Center,
    ) { Text(text, style = bType(BTypography.keypad), color = c.textPrimary, textAlign = TextAlign.Center) }
}

@Composable
fun ErrorLine(error: UiText?) {
    if (error != null) Text(error.resolve(), style = bType(BTypography.callout), color = BTheme.colors.danger, modifier = Modifier.padding(top = BSpacing.xs))
}

@Composable
fun SurfaceCard(modifier: Modifier = Modifier, content: @Composable () -> Unit) {
    Column(
        modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.lg)).background(BTheme.colors.surface).padding(BSpacing.md),
        verticalArrangement = Arrangement.spacedBy(BSpacing.sm),
    ) { content() }
}

/** A Phosphor glyph, tinted. Bold for small UI glyphs, Regular for inactive tabs, Fill for selected. */
@Composable
fun Ph(icon: PhIcon, weight: PhWeight = PhWeight.Regular, size: Dp = 24.dp, tint: Color = BTheme.colors.textPrimary, description: String? = null) {
    androidx.compose.material3.Icon(
        painter = painterResource(icon.res(weight)),
        contentDescription = description,
        tint = tint,
        modifier = Modifier.size(size),
    )
}

/** Tap target with the shared press-scale, for anything that isn't a full-width button. */
fun Modifier.pressable(onClick: () -> Unit, role: Role = Role.Button): Modifier = composed {
    val source = remember { MutableInteractionSource() }
    val pressed by source.collectIsPressedAsState()
    val scale by animateFloatAsState(if (pressed) 0.96f else 1f, tween(110), label = "pressable")
    this.scale(scale).clickable(source, indication = null, role = role, onClick = onClick)
}

@Composable
fun StatusPill(text: String, foreground: Color, background: Color) {
    Text(
        text, style = bType(BTypography.caption, FontWeight.SemiBold), color = foreground,
        modifier = Modifier.clip(CircleShape).background(background).padding(horizontal = BSpacing.xs, vertical = 3.dp),
    )
}

@Composable
fun InitialsAvatar(initials: String, size: Dp = BSize.avatar, dark: Boolean = true, inset: Boolean = false) {
    val c = BTheme.colors
    // `inset` is the iOS list avatar: page-coloured disc with a hairline and accent initials, readable on a card.
    val bg = when { inset -> c.background; dark -> c.ink; else -> c.surface }
    val fg = when { inset -> c.accent; dark -> c.onInk; else -> c.textPrimary }
    Box(
        Modifier.size(size).clip(CircleShape).background(bg).then(if (inset) Modifier.border(1.dp, c.separator, CircleShape) else Modifier),
        contentAlignment = Alignment.Center,
    ) { Text(initials, style = bType(BTypography.headline), color = fg) }
}

/**
 * Account masks ("telebirr •••3344"): Manrope's bullet is very wide, so the dots are set in the system face
 * where they sit tight, as they do on iOS.
 */
fun String.masked(): androidx.compose.ui.text.AnnotatedString = androidx.compose.ui.text.buildAnnotatedString {
    for (ch in this@masked) {
        if (ch == '•') withStyle(androidx.compose.ui.text.SpanStyle(fontFamily = androidx.compose.ui.text.font.FontFamily.SansSerif, letterSpacing = 0.sp)) { append(ch) } else append(ch)
    }
}

/** Round flag for a region code, from the vendored circle-flags set (`design/flags`, rendered by `tools/flags`). No emoji. */
@Composable
fun FlagIcon(regionCode: String, size: Dp = 28.dp) {
    val context = androidx.compose.ui.platform.LocalContext.current
    val id = remember(regionCode) { context.resources.getIdentifier("flag_${regionCode.lowercase()}", "drawable", context.packageName) }
    Box(Modifier.size(size).clip(CircleShape).border(1.dp, BTheme.colors.separator, CircleShape), contentAlignment = Alignment.Center) {
        if (id != 0) androidx.compose.foundation.Image(painterResource(id), null, Modifier.size(size))
    }
}

/** Indeterminate ring spinner in our own drawing, not Material's `CircularProgressIndicator`. */
@Composable
fun Spinner(color: Color = BTheme.colors.accent, size: Dp = 22.dp) {
    val t = androidx.compose.animation.core.rememberInfiniteTransition(label = "spin")
    val angle by t.animateFloat(0f, 360f, androidx.compose.animation.core.infiniteRepeatable(tween(900, easing = androidx.compose.animation.core.LinearEasing)), label = "angle")
    androidx.compose.foundation.Canvas(Modifier.size(size).semantics { contentDescription = "Loading" }) {
        val w = 2.5.dp.toPx()
        drawArc(color.copy(alpha = 0.25f), 0f, 360f, false, style = androidx.compose.ui.graphics.drawscope.Stroke(w))
        drawArc(color, angle, 90f, false, style = androidx.compose.ui.graphics.drawscope.Stroke(w, cap = androidx.compose.ui.graphics.StrokeCap.Round))
    }
}
