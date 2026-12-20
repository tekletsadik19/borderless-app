package com.borderless.android.widget

import android.app.PendingIntent
import android.appwidget.AppWidgetManager
import android.appwidget.AppWidgetProvider
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.widget.RemoteViews
import com.borderless.android.MainActivity
import com.borderless.android.R
import com.borderless.android.wallet.Currency
import java.text.NumberFormat
import java.util.Locale

/** Today's birr rates on the Home Screen (the euro up front, the other currencies beside it); tapping it opens Send (iOS `RateWidget`). */
class RateWidget : AppWidgetProvider() {
    override fun onUpdate(context: Context, manager: AppWidgetManager, ids: IntArray) {
        ids.forEach { manager.updateAppWidget(it, views(context)) }
    }

    companion object {
        /** Extra on the launch intent: the widget asks for Send straight away. */
        const val OPEN_SEND = "open_send"
        /** The euro is the hero; the panel lists the other currencies people send from. */
        private val OTHERS = Currency.entries.filter { it != Currency.EUR }.take(4)
        private val FLAGS = mapOf("EU" to R.drawable.flag_eu, "US" to R.drawable.flag_us, "GB" to R.drawable.flag_gb, "SE" to R.drawable.flag_se, "NO" to R.drawable.flag_no)

        fun views(context: Context, rate: Double = Currency.EUR.etbRate, locale: Locale = Locale.getDefault()): RemoteViews {
            val v = RemoteViews(context.packageName, R.layout.rate_widget)
            val two = NumberFormat.getNumberInstance(locale).apply { minimumFractionDigits = 2; maximumFractionDigits = 2 }
            v.setImageViewResource(R.id.widget_flag_eu, R.drawable.flag_eu)
            v.setImageViewResource(R.id.widget_flag_et, R.drawable.flag_et)
            fun text(id: Int, value: String, font: Int, sp: Float, tabular: Boolean = false) {
                v.setImageViewBitmap(id, TextBitmap.render(context, value, font, sp, tabular))
                v.setContentDescription(id, value)
            }
            text(R.id.widget_label, context.getString(R.string.widget_one_eur), R.font.manrope_semibold, 12f)
            text(R.id.widget_rate, two.format(rate), R.font.manrope_display_extrabold, 28f)
            text(R.id.widget_unit, context.getString(R.string.widget_etb), R.font.manrope_semibold, 12f)
            text(R.id.widget_send, context.getString(R.string.send_money), R.font.manrope_bold, 14f)
            val flag = intArrayOf(R.id.row_flag_1, R.id.row_flag_2, R.id.row_flag_3, R.id.row_flag_4)
            val code = intArrayOf(R.id.row_code_1, R.id.row_code_2, R.id.row_code_3, R.id.row_code_4)
            val value = intArrayOf(R.id.row_rate_1, R.id.row_rate_2, R.id.row_rate_3, R.id.row_rate_4)
            OTHERS.forEachIndexed { i, c ->
                FLAGS[c.region]?.let { v.setImageViewResource(flag[i], it) }
                text(code[i], "1 ${c.code}", R.font.manrope_semibold, 12f)
                text(value[i], two.format(c.etbRate), R.font.manrope_extrabold, 14f, tabular = true)
            }
            val open = Intent(context, MainActivity::class.java).putExtra(OPEN_SEND, true).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP)
            v.setOnClickPendingIntent(R.id.widget_root, PendingIntent.getActivity(context, 0, open, PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE))
            return v
        }

        private fun component(context: Context) = ComponentName(context, RateWidget::class.java)

        fun isInstalled(context: Context) = AppWidgetManager.getInstance(context).getAppWidgetIds(component(context)).isNotEmpty()

        /** Android, unlike iOS, can offer to place the widget itself; the launcher asks the person to confirm. */
        fun canPin(context: Context) = AppWidgetManager.getInstance(context).isRequestPinAppWidgetSupported

        fun requestPin(context: Context): Boolean =
            canPin(context) && AppWidgetManager.getInstance(context).requestPinAppWidget(component(context), null, null)
    }
}
