package com.borderless.android.widget

import androidx.compose.foundation.background
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.unit.sp
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.borderless.android.R
import com.borderless.android.design.BRadius
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.BPage
import com.borderless.android.design.ButtonStyle
import com.borderless.android.design.PrimaryButton
import com.borderless.android.design.bType
import com.borderless.android.design.outfitType
import com.borderless.android.wallet.Currency
import kotlinx.coroutines.delay
import java.text.NumberFormat

/**
 * How to put the rate widget on the Home Screen (iOS `WidgetPromptView`). Unlike iOS, Android can offer to place it,
 * so the primary action asks the launcher; the three steps are the manual way.
 */
@Composable
fun RateWidgetGuide(onDone: () -> Unit) {
    val c = BTheme.colors
    val context = LocalContext.current
    val steps = listOf(
        stringResource(R.string.widget_step_hold),
        stringResource(R.string.widget_step_widgets),
        stringResource(R.string.widget_step_pick),
    )
    // The steps take turns lighting up, a slow nudge through the order.
    var active by remember { mutableIntStateOf(0) }
    LaunchedEffect(Unit) { while (true) { delay(1800); active = (active + 1) % steps.size } }
    val canPin = remember { RateWidget.canPin(context) }
    BPage(
        onDone, title = null,
        footer = {
            Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                if (canPin) PrimaryButton(stringResource(R.string.add_to_home_screen)) { RateWidget.requestPin(context); onDone() }
                PrimaryButton(if (canPin) stringResource(R.string.not_now) else stringResource(R.string.got_it), style = if (canPin) ButtonStyle.Secondary else ButtonStyle.Primary, onClick = onDone)
            }
        },
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(BSpacing.lg)) {
            Preview()
            Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                Text(stringResource(R.string.keep_the_rate_on_your_home_screen), style = bType(BTypography.title), color = c.textPrimary)
                Text(stringResource(R.string.see_today_s_euro_to_birr_rate_without_op), style = bType(BTypography.body), color = c.textSecondary)
            }
            Column(verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
                steps.forEachIndexed { i, text ->
                    val lit = i == active
                    Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.sm), verticalAlignment = Alignment.CenterVertically) {
                        Box(Modifier.size(30.dp).clip(CircleShape).background(if (lit) c.accent else c.accent.copy(alpha = 0.12f)), contentAlignment = Alignment.Center) {
                            Text("${i + 1}", style = bType(BTypography.callout), color = if (lit) c.onAccent else c.accent)
                        }
                        Text(text, style = bType(BTypography.callout), color = if (lit) c.textPrimary else c.textSecondary, modifier = Modifier.weight(1f))
                    }
                }
            }
        }
    }
}

/** The widget as it will look, drawn from the same numbers the real one shows. */
@Composable
private fun Preview() {
    val c = BTheme.colors
    val rate = Currency.EUR.etbRate
    val two = remember { NumberFormat.getNumberInstance().apply { minimumFractionDigits = 2; maximumFractionDigits = 2 } }
    val none = remember { NumberFormat.getNumberInstance().apply { maximumFractionDigits = 0 } }
    Row(
        Modifier.fillMaxWidth()
            .height(132.dp)
            .clip(RoundedCornerShape(26.dp))
            .background(
                Brush.radialGradient(
                    colors = listOf(c.accent.copy(alpha = 0.14f), c.background),
                    center = Offset(900f, -100f),
                    radius = 900f,
                ),
            )
            .padding(16.dp),
        horizontalArrangement = Arrangement.spacedBy(BSpacing.sm), verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            Row(horizontalArrangement = Arrangement.spacedBy((-8).dp)) {
                com.borderless.android.design.FlagIcon("EU", 26.dp)
                com.borderless.android.design.FlagIcon("ET", 26.dp)
            }
            Text(stringResource(R.string.widget_one_eur), style = outfitType(BTypography.caption), color = c.textSecondary)
            Row(verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(3.dp)) {
                Text(two.format(rate), style = outfitType(BTypography.hero, androidx.compose.ui.text.font.FontWeight.ExtraBold).copy(fontSize = 38.sp), color = c.textPrimary, maxLines = 1, softWrap = false)
                Text(stringResource(R.string.widget_etb), style = outfitType(BTypography.caption, androidx.compose.ui.text.font.FontWeight.SemiBold), color = c.textSecondary, maxLines = 1, softWrap = false, modifier = Modifier.padding(bottom = 6.dp))
            }
            Box(Modifier.padding(top = BSpacing.xs).clip(CircleShape).background(c.accent).padding(horizontal = 12.dp, vertical = 6.dp)) {
                Text(stringResource(R.string.send_money), style = outfitType(BTypography.caption, androidx.compose.ui.text.font.FontWeight.SemiBold), color = c.onAccent)
            }
        }
        Column(Modifier.weight(1f).clip(RoundedCornerShape(BRadius.md)).background(c.surface).padding(horizontal = BSpacing.sm, vertical = BSpacing.xs)) {
            intArrayOf(50, 100, 200).forEach { euros ->
                Row(Modifier.fillMaxWidth().padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                    Text("€$euros", style = outfitType(BTypography.callout), color = c.textSecondary, modifier = Modifier.weight(1f))
                    Text(none.format(euros * rate), style = outfitType(BTypography.callout, androidx.compose.ui.text.font.FontWeight.Bold), color = c.textPrimary)
                    Text(" " + stringResource(R.string.widget_etb), style = outfitType(BTypography.caption), color = c.textSecondary)
                }
            }
        }
    }
}
