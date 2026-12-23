package com.borderless.android.design

import com.borderless.android.R
import androidx.compose.ui.res.stringResource
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.core.animateFloat
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.draggable
import androidx.compose.foundation.gestures.rememberDraggableState
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.semantics.toggleableState
import androidx.compose.ui.state.ToggleableState
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlin.math.roundToInt

/** Field on the surface colour, 48dp tall, like the iOS rounded `TextField`. */
@Composable
fun BTextField(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    modifier: Modifier = Modifier,
    keyboardOptions: KeyboardOptions = KeyboardOptions.Default,
    monospacedDigits: Boolean = false,
    focusRequester: FocusRequester? = null,
    leading: (@Composable () -> Unit)? = null,
    trailing: (@Composable () -> Unit)? = null,
    label: String? = null,
    visualTransformation: VisualTransformation = VisualTransformation.None,
) {
    val c = BTheme.colors
    var style = bType(BTypography.body).copy(color = c.textPrimary)
    if (monospacedDigits) style = style.copy(fontFeatureSettings = "tnum")
    Row(
        modifier.fillMaxWidth().heightIn(min = BSize.field).clip(RoundedCornerShape(BRadius.md)).background(c.surface).padding(horizontal = BSpacing.md),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        leading?.invoke()
        Box(Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
            if (value.isEmpty()) Text(placeholder, style = bType(BTypography.body), color = c.textSecondary)
            // The field owns its text and cursor and only reports changes, so a fast typist (or an IME that commits
            // several characters at once) never races a state round trip; the owner may still rewrite the text.
            var field by remember { mutableStateOf(TextFieldValue(value, TextRange(value.length))) }
            if (field.text != value) field = TextFieldValue(value, TextRange(value.length))
            BasicTextField(
                value = field, onValueChange = { field = it; if (it.text != value) onValueChange(it.text) }, singleLine = true, textStyle = style,
                cursorBrush = SolidColor(c.accent), keyboardOptions = keyboardOptions,
                visualTransformation = visualTransformation,
                modifier = Modifier.fillMaxWidth().let { if (focusRequester != null) it.focusRequester(focusRequester) else it }
                    .semantics { contentDescription = label ?: placeholder },
            )
        }
        trailing?.invoke()
    }
}

val WordsKeyboard = KeyboardOptions(capitalization = KeyboardCapitalization.Words)

/** Search box with a magnifier and a clear button, as on the iOS Recipients tab. */
@Composable
fun SearchField(value: String, onValueChange: (String) -> Unit, placeholder: String, modifier: Modifier = Modifier) {
    val c = BTheme.colors
    BTextField(
        value, onValueChange, placeholder, modifier,
        leading = { Ph(PhIcon.magnifyingGlass, PhWeight.Regular, 16.dp, c.textSecondary); androidx.compose.foundation.layout.Spacer(Modifier.width(BSpacing.xs)) },
        trailing = {
            if (value.isNotEmpty()) Box(
                Modifier.size(28.dp).clip(CircleShape).background(c.background).pressable({ onValueChange("") }),
                contentAlignment = Alignment.Center,
            ) { Ph(PhIcon.x, PhWeight.Bold, 12.dp, c.textSecondary, stringResource(R.string.clear_search)) }
        },
    )
}

/** Pill choice (rail, location). Selected is the accent fill, like the iOS capsule pickers. */
@Composable
fun ChoicePill(title: String, selected: Boolean, onClick: () -> Unit) {
    val c = BTheme.colors
    val bg by animateColorAsState(if (selected) c.accent else c.surface, tween(140), label = "pill")
    Box(
        Modifier.heightIn(min = 44.dp).clip(CircleShape).background(bg).pressable(onClick, Role.RadioButton).padding(horizontal = BSpacing.md)
            .semantics { this.role = Role.RadioButton; stateDescription = if (selected) "Selected" else "Not selected" },
        contentAlignment = Alignment.Center,
    ) { Text(title, style = bType(BTypography.headline), color = if (selected) c.onAccent else c.textPrimary) }
}

@Composable
fun ChoiceRow(content: @Composable () -> Unit) {
    Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) { content() }
}

/** Our own switch: 51x31 track, springy knob, accent when on. */
@Composable
fun BSwitch(checked: Boolean, onCheckedChange: (Boolean) -> Unit, label: String, modifier: Modifier = Modifier) {
    val c = BTheme.colors
    val track by animateColorAsState(if (checked) c.accent else c.separator, tween(160), label = "track")
    val knob by androidx.compose.animation.core.animateDpAsState(if (checked) 22.dp else 2.dp, spring(0.7f, Spring.StiffnessMedium), label = "knob")
    val haptic = androidx.compose.ui.platform.LocalHapticFeedback.current
    Box(
        modifier.size(width = 51.dp, height = 31.dp).clip(CircleShape).background(track)
            .clickable(role = Role.Switch) { haptic.performHapticFeedback(androidx.compose.ui.hapticfeedback.HapticFeedbackType.TextHandleMove); onCheckedChange(!checked) }
            .semantics { contentDescription = label; toggleableState = if (checked) ToggleableState.On else ToggleableState.Off },
    ) {
        Box(Modifier.offset(knob, 2.dp).size(27.dp).clip(CircleShape).background(Color.White))
    }
}

class SwipeAction(val title: String, val icon: PhIcon, val tint: Color, val onClick: () -> Unit)

/**
 * Row that reveals actions on a leading (swipe right) or trailing (swipe left) drag, like iOS `SwipeableRow`.
 * Screen readers get the same actions as accessibility custom actions.
 */
@Composable
fun SwipeableRow(
    leading: List<SwipeAction>,
    trailing: List<SwipeAction>,
    modifier: Modifier = Modifier,
    background: Color = BTheme.colors.surface,
    onClick: () -> Unit,
    content: @Composable () -> Unit,
) {
    val density = LocalDensity.current
    val actionWidth = 76.dp
    val leadPx = with(density) { (actionWidth * leading.size).toPx() }
    val trailPx = with(density) { (actionWidth * trailing.size).toPx() }
    val offset = remember { Animatable(0f) }
    val scope = rememberCoroutineScope()
    fun settle(target: Float) = scope.launch { offset.animateTo(target, spring(0.8f, Spring.StiffnessMediumLow)) }
    fun run(a: SwipeAction) { settle(0f); a.onClick() }
    Box(
        modifier.fillMaxWidth().semantics {
            customActions = (leading + trailing).map { a -> CustomAccessibilityAction(a.title) { a.onClick(); true } }
        },
    ) {
        Row(Modifier.matchParentSize(), horizontalArrangement = Arrangement.Start) {
            leading.forEach { ActionCell(it, actionWidth) { run(it) } }
        }
        Row(Modifier.matchParentSize(), horizontalArrangement = Arrangement.End) {
            trailing.forEach { ActionCell(it, actionWidth) { run(it) } }
        }
        Box(
            Modifier.fillMaxWidth().offset { IntOffset(offset.value.roundToInt(), 0) }.background(background)
                .draggable(
                    rememberDraggableState { d -> scope.launch { offset.snapTo((offset.value + d).coerceIn(-trailPx, leadPx)) } },
                    Orientation.Horizontal,
                    onDragStopped = { v ->
                        val o = offset.value
                        settle(when {
                            o > leadPx * 0.4f || (v > 900f && leading.isNotEmpty()) -> leadPx
                            o < -trailPx * 0.4f || (v < -900f && trailing.isNotEmpty()) -> -trailPx
                            else -> 0f
                        }.let { if (it > 0f && leading.isEmpty()) 0f else if (it < 0f && trailing.isEmpty()) 0f else it })
                    },
                )
                .clickable(MutableInteractionSource(), null, role = Role.Button) { if (offset.value != 0f) settle(0f) else onClick() },
        ) { content() }
    }
}

@Composable
private fun ActionCell(a: SwipeAction, width: Dp, onClick: () -> Unit) {
    val fg = if (a.tint.luminance() > 0.35f) Color(0xFF0B1220) else Color.White
    Column(
        Modifier.width(width).fillMaxHeight().background(a.tint).clickable(role = Role.Button, onClick = onClick),
        horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center,
    ) {
        Ph(a.icon, PhWeight.Bold, 20.dp, fg)
        Text(a.title, style = bType(BTypography.caption, FontWeight.SemiBold), color = fg, modifier = Modifier.padding(top = 2.dp))
    }
}

/** Tiny grey-to-surface skeleton block, the iOS `SkeletonBlock`. Pulses unless animations are off. */
@Composable
fun SkeletonBlock(width: Dp? = null, height: Dp, radius: Dp = BRadius.sm, circle: Boolean = false) {
    val c = BTheme.colors
    val t = androidx.compose.animation.core.rememberInfiniteTransition(label = "skeleton")
    val alpha by t.animateFloat(0.45f, 1f, androidx.compose.animation.core.infiniteRepeatable(tween(900), androidx.compose.animation.core.RepeatMode.Reverse), label = "a")
    val shape = if (circle) CircleShape else RoundedCornerShape(radius)
    Box(
        (if (width != null) Modifier.width(width) else if (circle) Modifier.width(height) else Modifier.fillMaxWidth())
            .height(height).clip(shape).background(c.separator.copy(alpha = alpha)),
    )
}
