package com.borderless.android.design

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp
import com.borderless.android.R

private val LocalColors = staticCompositionLocalOf { BLightColors }

/** Token access: `BTheme.colors.accent`, `BTheme.type(BTypography.hero)`. */
object BTheme {
    val colors: BColors @Composable @ReadOnlyComposable get() = LocalColors.current
}

/** One family, Manrope: heavier display cuts for headlines and money (same as iOS). */
private val Text = FontFamily(
    Font(R.font.manrope_regular, FontWeight.Normal),
    Font(R.font.manrope_medium, FontWeight.Medium),
    Font(R.font.manrope_semibold, FontWeight.SemiBold),
    Font(R.font.manrope_bold, FontWeight.Bold),
    Font(R.font.manrope_extrabold, FontWeight.ExtraBold),
)
private val Display = FontFamily(
    Font(R.font.manrope_display_semibold, FontWeight.SemiBold),
    Font(R.font.manrope_display_bold, FontWeight.Bold),
    Font(R.font.manrope_display_extrabold, FontWeight.ExtraBold),
)

/** Outfit is used by the launcher widget so its compact numbers stay open and readable. */
private val Outfit = FontFamily(Font(R.font.outfit, FontWeight.Normal))

fun bType(token: BTypeToken, weight: FontWeight = token.weight): TextStyle {
    val display = token.face == BFace.Display
    return TextStyle(
        fontFamily = if (display) Display else Text,
        fontWeight = weight,
        fontSize = token.size.sp,
        // Display cuts carry a tight 1.2 line box and -2% tracking, like iOS.
        lineHeight = (token.size * if (display) 1.2f else 1.4f).sp,
        letterSpacing = if (display) (-token.size * 0.02f).sp else 0.sp,
    )
}

fun outfitType(token: BTypeToken, weight: FontWeight = token.weight): TextStyle = TextStyle(
    fontFamily = Outfit,
    fontWeight = weight,
    fontSize = token.size.sp,
    lineHeight = (token.size * 1.4f).sp,
)

@Composable
fun BorderlessTheme(dark: Boolean = isSystemInDarkTheme(), content: @Composable () -> Unit) {
    val c = if (dark) BDarkColors else BLightColors
    val scheme = if (dark) {
        darkColorScheme(primary = c.accent, onPrimary = c.onAccent, background = c.background,
            onBackground = c.textPrimary, surface = c.surface, onSurface = c.textPrimary, error = c.danger)
    } else {
        lightColorScheme(primary = c.accent, onPrimary = c.onAccent, background = c.background,
            onBackground = c.textPrimary, surface = c.surface, onSurface = c.textPrimary, error = c.danger)
    }
    CompositionLocalProvider(LocalColors provides c) {
        MaterialTheme(colorScheme = scheme, content = content)
    }
}
