package com.borderless.android.design

import com.borderless.android.R
import androidx.compose.ui.res.stringResource
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.MutableTransitionState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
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
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties

/**
 * A full-screen page that slides in from the right, with a back button and an optional pinned footer.
 * The app has no bottom sheets: anything that used to be one is a page like this, and confirmations are [BDialog].
 * System Back and the back button both close it after the exit animation.
 */
@Composable
fun BPage(
    onDismiss: () -> Unit,
    title: String? = null,
    footer: (@Composable () -> Unit)? = null,
    content: @Composable () -> Unit,
) {
    val c = BTheme.colors
    val visible = remember { MutableTransitionState(false).apply { targetState = true } }
    fun close() { visible.targetState = false }
    // Report the dismissal only after the exit animation, so the content never vanishes mid-slide.
    LaunchedEffect(visible.currentState, visible.targetState) {
        if (!visible.targetState && !visible.currentState) onDismiss()
    }
    Dialog(
        onDismissRequest = ::close,
        properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false),
    ) {
        AnimatedVisibility(
            visible,
            enter = slideInHorizontally(tween(280)) { it / 3 } + fadeIn(tween(220)),
            exit = slideOutHorizontally(tween(220)) { it / 3 } + fadeOut(tween(180)),
        ) {
            Box(Modifier.fillMaxSize().background(c.background), contentAlignment = Alignment.TopCenter) {
                Column(Modifier.fillMaxSize().widthIn(max = 600.dp).statusBarsPadding().navigationBarsPadding().imePadding()) {
                    Row(Modifier.fillMaxWidth().heightIn(min = BSize.topBar).padding(horizontal = BSpacing.lg), verticalAlignment = Alignment.CenterVertically) {
                        Box(
                            Modifier.size(40.dp).clip(CircleShape).background(c.surface).pressable(::close),
                            contentAlignment = Alignment.Center,
                        ) { Ph(PhIcon.caretLeft, PhWeight.Bold, 18.dp, c.textPrimary, stringResource(R.string.back)) }
                    }
                    Column(
                        Modifier.weight(1f).fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = BSpacing.lg),
                        verticalArrangement = Arrangement.spacedBy(BSpacing.md),
                    ) {
                        if (title != null) Text(title, style = bType(BTypography.largeTitle), color = c.textPrimary, modifier = Modifier.padding(top = BSpacing.xs))
                        content()
                        Box(Modifier.size(BSpacing.sm))
                    }
                    if (footer != null) Column(Modifier.padding(horizontal = BSpacing.lg).padding(top = BSpacing.sm, bottom = BSpacing.md)) { footer() }
                }
            }
        }
    }
}

/**
 * A full-screen flow (add money, convert) that slides in from the right and has no header of its own:
 * the content draws its own close button and calls the supplied `close` (iOS `fullScreenCover`).
 */
@Composable
fun BFlow(onDismiss: () -> Unit, content: @Composable (close: () -> Unit) -> Unit) {
    val c = BTheme.colors
    val visible = remember { MutableTransitionState(false).apply { targetState = true } }
    fun close() { visible.targetState = false }
    LaunchedEffect(visible.currentState, visible.targetState) {
        if (!visible.targetState && !visible.currentState) onDismiss()
    }
    Dialog(onDismissRequest = ::close, properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        AnimatedVisibility(
            visible,
            enter = slideInHorizontally(tween(280)) { it / 3 } + fadeIn(tween(220)),
            exit = slideOutHorizontally(tween(220)) { it / 3 } + fadeOut(tween(180)),
        ) {
            Box(Modifier.fillMaxSize().background(c.background)) { content(::close) }
        }
    }
}

/** A small centered confirmation (iOS `confirmationDialog` / alert). Tap outside or Back cancels. */
@Composable
fun BDialog(
    title: String,
    message: String?,
    confirmLabel: String,
    onDismiss: () -> Unit,
    destructive: Boolean = false,
    dismissLabel: String? = null,
    onConfirm: () -> Unit,
) {
    val c = BTheme.colors
    Dialog(onDismissRequest = onDismiss, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        Box(Modifier.fillMaxSize().clickable(MutableInteractionSource(), null) { onDismiss() }, contentAlignment = Alignment.Center) {
            Column(
                Modifier.padding(horizontal = BSpacing.xl).widthIn(max = 420.dp).fillMaxWidth()
                    .clip(RoundedCornerShape(BRadius.lg)).background(c.background)
                    .clickable(MutableInteractionSource(), null) {}.padding(BSpacing.lg),
                verticalArrangement = Arrangement.spacedBy(BSpacing.sm),
            ) {
                Text(title, style = bType(BTypography.title), color = c.textPrimary, textAlign = TextAlign.Start)
                if (message != null) Text(message, style = bType(BTypography.body), color = c.textSecondary)
                Box(Modifier.size(BSpacing.xxs))
                PrimaryButton(confirmLabel, style = if (destructive) ButtonStyle.Ink else ButtonStyle.Primary, onClick = onConfirm)
                PrimaryButton(dismissLabel ?: stringResource(R.string.cancel), style = ButtonStyle.Outline, onClick = onDismiss)
            }
        }
    }
}
