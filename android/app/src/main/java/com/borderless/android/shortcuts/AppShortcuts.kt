package com.borderless.android.shortcuts

import android.content.Context
import android.content.Intent
import androidx.core.content.pm.ShortcutInfoCompat
import androidx.core.content.pm.ShortcutManagerCompat
import androidx.core.graphics.drawable.IconCompat
import com.borderless.android.MainActivity
import com.borderless.android.R
import com.borderless.android.send.Recipient

/** Where a launcher shortcut, or the rate widget, sends the person on launch (iOS App Intents: Send money, Add money, Send to a saved recipient). */
sealed interface ShortcutTarget {
    data object Send : ShortcutTarget
    data object AddMoney : ShortcutTarget
    data class SendTo(val recipientId: String) : ShortcutTarget
}

object AppShortcuts {
    private const val EXTRA = "shortcut_target"
    private const val RECIPIENT_EXTRA = "shortcut_recipient"
    private const val MAX_RECIPIENTS = 2

    fun intent(context: Context, target: ShortcutTarget): Intent =
        Intent(context, MainActivity::class.java).setAction(Intent.ACTION_VIEW).apply {
            when (target) {
                ShortcutTarget.Send -> putExtra(EXTRA, "send")
                ShortcutTarget.AddMoney -> putExtra(EXTRA, "add_money")
                is ShortcutTarget.SendTo -> { putExtra(EXTRA, "send_to"); putExtra(RECIPIENT_EXTRA, target.recipientId) }
            }
        }

    /** Reads the target out of a launch intent. The rate widget's older "open send" extra still counts as Send. */
    fun from(intent: Intent?): ShortcutTarget? = when (intent?.getStringExtra(EXTRA)) {
        "send" -> ShortcutTarget.Send
        "add_money" -> ShortcutTarget.AddMoney
        "send_to" -> intent.getStringExtra(RECIPIENT_EXTRA)?.let { ShortcutTarget.SendTo(it) }
        else -> if (intent?.getBooleanExtra(com.borderless.android.widget.RateWidget.OPEN_SEND, false) == true) ShortcutTarget.Send else null
    }

    /** Long-press menu on the app icon: Send money, Add money, then the people sent to most recently saved. */
    fun publish(context: Context, recipients: List<Recipient>) {
        val shortcuts = buildList {
            add(shortcut(context, "send", context.getString(R.string.send_money), R.drawable.shortcut_send, ShortcutTarget.Send))
            add(shortcut(context, "add_money", context.getString(R.string.add_money), R.drawable.shortcut_add, ShortcutTarget.AddMoney))
            recipients.take(MAX_RECIPIENTS).forEach {
                add(shortcut(context, "to_${it.id}", it.displayName, R.drawable.shortcut_person, ShortcutTarget.SendTo(it.id), "${context.getString(R.string.send_money)} · ${it.displayName}"))
            }
        }
        ShortcutManagerCompat.setDynamicShortcuts(context, shortcuts)
    }

    /** Signing out removes the saved people from the launcher too. */
    fun clear(context: Context) = ShortcutManagerCompat.removeAllDynamicShortcuts(context)

    private fun shortcut(context: Context, id: String, label: String, icon: Int, target: ShortcutTarget, longLabel: String = label) =
        ShortcutInfoCompat.Builder(context, id)
            .setShortLabel(label)
            .setLongLabel(longLabel)
            .setIcon(IconCompat.createWithResource(context, icon))
            .setIntent(intent(context, target))
            .build()
}
