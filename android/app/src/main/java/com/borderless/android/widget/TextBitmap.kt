package com.borderless.android.widget

import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.util.TypedValue
import androidx.annotation.FontRes
import androidx.core.content.res.ResourcesCompat

/**
 * Text for a widget. The launcher draws a widget and cannot load the app's bundled fonts, so a `TextView`
 * silently falls back to the system font. This draws the text with the app's own typeface into a white bitmap;
 * the layout tints it with a colour resource, which keeps light and dark mode working.
 */
object TextBitmap {
    fun render(context: Context, text: String, @FontRes font: Int, sp: Float, tabularFigures: Boolean = false): Bitmap {
        val metrics = context.resources.displayMetrics
        val paint = Paint(Paint.ANTI_ALIAS_FLAG or Paint.SUBPIXEL_TEXT_FLAG).apply {
            typeface = ResourcesCompat.getFont(context, font)
            textSize = TypedValue.applyDimension(TypedValue.COMPLEX_UNIT_SP, sp, metrics)
            color = Color.WHITE
            if (tabularFigures) fontFeatureSettings = "tnum"
        }
        // Cut to the ink, not the font's line box: a line box adds several dp of empty space above and below.
        val bounds = android.graphics.Rect().also { paint.getTextBounds(text, 0, text.length, it) }
        val width = (Math.ceil(paint.measureText(text).toDouble()).toInt() + 2).coerceAtLeast(1)
        val height = bounds.height().coerceAtLeast(1) + 2
        return Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888).also {
            // The density makes the bitmap's size in dp match what was asked for.
            it.density = metrics.densityDpi
            Canvas(it).drawText(text, 1f, -bounds.top + 1f, paint)
        }
    }
}
