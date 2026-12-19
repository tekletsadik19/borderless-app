package com.borderless.android.design

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.draggable
import androidx.compose.foundation.gestures.rememberDraggableState
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import kotlin.math.roundToInt

/**
 * The one bottom sheet (iOS `.sheet`): scrim, slide-up panel with a grabber, drag down or tap outside to dismiss,
 * Back dismisses, rides above the keyboard. Built on a bare `Dialog` window, not Material's `ModalBottomSheet`.
 */
@Composable
fun BSheet(
    onDismiss: () -> Unit,
    title: String? = null,
    fullHeight: Boolean = false,
    content: @Composable () -> Unit,
) {
    val c = BTheme.colors
    val visible = remember { MutableTransitionState(false).apply { targetState = true } }
    var dragPx by remember { mutableFloatStateOf(0f) }
    val closeThreshold = with(LocalDensity.current) { 110.dp.toPx() }
    fun close() { visible.targetState = false }
    // Report the dismissal only after the exit animation, so the content never vanishes mid-slide.
    LaunchedEffect(visible.currentState, visible.targetState) {
        if (!visible.targetState && !visible.currentState) onDismiss()
    }
    Dialog(
        onDismissRequest = ::close,
        properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false),
    ) {
        Box(Modifier.fillMaxSize()) {
            AnimatedVisibility(visible, enter = fadeIn(tween(220)), exit = fadeOut(tween(180))) {
                Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.42f)).clickable(MutableInteractionSource(), null) { close() })
            }
            AnimatedVisibility(
                visible,
                modifier = Modifier.align(Alignment.BottomCenter),
                enter = slideInVertically(tween(300)) { it },
                exit = slideOutVertically(tween(220)) { it },
            ) {
                Column(
                    Modifier.fillMaxWidth()
                        .then(if (fullHeight) Modifier.fillMaxSize().statusBarsPadding().padding(top = BSpacing.lg) else Modifier.statusBarsPadding().padding(top = 56.dp))
                        .offset { IntOffset(0, dragPx.roundToInt().coerceAtLeast(0)) }
                        .clip(RoundedCornerShape(topStart = BRadius.lg, topEnd = BRadius.lg))
                        .background(c.background)
                        .imePadding(),
                ) {
                    // Grabber area is the drag handle; the body scrolls independently.
                    Box(
                        Modifier.fillMaxWidth().heightIn(min = 28.dp)
                            .draggable(
                                rememberDraggableState { dragPx = (dragPx + it).coerceAtLeast(0f) },
                                Orientation.Vertical,
                                onDragStopped = { velocity ->
                                    if (dragPx > closeThreshold || velocity > 1400f) close() else dragPx = 0f
                                },
                            )
                            .semantics { contentDescription = "Drag down to close" },
                        contentAlignment = Alignment.Center,
                    ) { Box(Modifier.size(width = 40.dp, height = 4.dp).clip(CircleShape).background(c.separator)) }
                    Column(
                        Modifier.weight(1f, fill = fullHeight).fillMaxWidth().verticalScroll(rememberScrollState())
                            .padding(horizontal = BSpacing.lg).padding(bottom = BSpacing.lg).navigationBarsPadding(),
                        verticalArrangement = Arrangement.spacedBy(BSpacing.md),
                    ) {
                        SheetHeader(title, ::close)
                        content()
                    }
                }
            }
        }
    }
}

@Composable
private fun SheetHeader(title: String?, onClose: () -> Unit) {
    val c = BTheme.colors
    Row(Modifier.fillMaxWidth().heightIn(min = BSize.avatar), verticalAlignment = Alignment.CenterVertically) {
        if (title != null) Text(title, style = bType(BTypography.largeTitle), color = c.textPrimary, modifier = Modifier.weight(1f)) else Box(Modifier.weight(1f))
        Box(
            Modifier.size(BSize.avatar).clip(CircleShape).background(c.surface).pressable(onClose),
            contentAlignment = Alignment.Center,
        ) { Ph(PhIcon.x, PhWeight.Bold, 18.dp, c.textPrimary, "Close") }
    }
}
