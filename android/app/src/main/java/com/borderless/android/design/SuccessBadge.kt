package com.borderless.android.design

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathMeasure
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch

/** Delivered: the badge pops in and the tick draws itself (iOS `SuccessBadge`). */
@Composable
fun SuccessBadge(size: Dp = 88.dp) {
    val popped = remember { Animatable(0f) }
    val drawn = remember { Animatable(0f) }
    LaunchedEffect(Unit) {
        launch { popped.animateTo(1f, spring(0.68f, Spring.StiffnessMediumLow)) }
        launch { kotlinx.coroutines.delay(200); drawn.animateTo(1f, tween(350)) }
    }
    val bright = Color(0xFF40D98F); val deep = Color(0xFF0F9E5C)
    Canvas(Modifier.size(size * 1.55f).clearAndSetSemantics {}) {
        val s = size.toPx(); val c = center; val p = popped.value
        drawCircle(deep.copy(alpha = 0.07f * p), s * 1.55f / 2 * (0.55f + 0.45f * p), c)
        drawCircle(deep.copy(alpha = 0.13f * p), s * 1.26f / 2 * (0.6f + 0.4f * p), c)
        drawCircle(Brush.linearGradient(listOf(bright, deep), Offset(c.x - s / 2, c.y - s / 2), Offset(c.x + s / 2, c.y + s / 2)), s / 2 * (0.4f + 0.6f * p), c)
        val w = s * 0.4f; val h = s * 0.29f
        val tick = Path().apply { moveTo(c.x - w / 2, c.y - h / 2 + h * 0.55f); lineTo(c.x - w / 2 + w * 0.36f, c.y + h / 2); lineTo(c.x + w / 2, c.y - h / 2) }
        val out = Path(); val m = PathMeasure().apply { setPath(tick, false) }
        m.getSegment(0f, m.length * drawn.value, out, true)
        drawPath(out, Color.White, style = Stroke(s * 0.08f, cap = StrokeCap.Round, join = StrokeJoin.Round))
    }
}
