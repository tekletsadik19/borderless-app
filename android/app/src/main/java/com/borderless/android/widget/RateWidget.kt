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

/** Today's EUR to ETB rate on the Home Screen; tapping it opens Send (iOS `RateWidget`). */
class RateWidget : AppWidgetProvider() {
    override fun onUpdate(context: Context, manager: AppWidgetManager, ids: IntArray) {
        ids.forEach { manager.updateAppWidget(it, views(context)) }
    }

    companion object {
        /** Extra on the launch intent: the widget asks for Send straight away. */
        const val OPEN_SEND = "open_send"
        private val AMOUNTS = intArrayOf(50, 100, 200)

        fun views(context: Context, rate: Double = Currency.EUR.etbRate, locale: Locale = Locale.getDefault()): RemoteViews {
            val v = RemoteViews(context.packageName, R.layout.rate_widget)
            val two = NumberFormat.getNumberInstance(locale).apply { minimumFractionDigits = 2; maximumFractionDigits = 2 }
            val none = NumberFormat.getNumberInstance(locale).apply { maximumFractionDigits = 0 }
            v.setImageViewResource(R.id.widget_flag_eu, R.drawable.flag_eu)
            v.setImageViewResource(R.id.widget_flag_et, R.drawable.flag_et)
            v.setTextViewText(R.id.widget_rate, two.format(rate))
            val from = intArrayOf(R.id.row_from_1, R.id.row_from_2, R.id.row_from_3)
            val to = intArrayOf(R.id.row_to_1, R.id.row_to_2, R.id.row_to_3)
            AMOUNTS.forEachIndexed { i, euros ->
                v.setTextViewText(from[i], "€$euros")
                v.setTextViewText(to[i], none.format(euros * rate))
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
