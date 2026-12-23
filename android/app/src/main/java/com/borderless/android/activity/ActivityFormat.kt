package com.borderless.android.activity

import com.borderless.android.home.Money
import com.borderless.android.home.TransferItem
import com.borderless.android.home.TransferTone
import java.time.LocalDateTime
import java.time.YearMonth
import java.time.format.DateTimeFormatter
import java.util.Locale

/** How dates read in the history (iOS `ActivityFormat`). The words "Today", "Yesterday" and "This month" are passed in so they are translated. */
object ActivityFormat {
    fun initials(name: String) = name.split(' ').take(2).mapNotNull { it.firstOrNull() }.joinToString("").uppercase()

    /** "Today", "Yesterday", or "12 Sep" (with the year once it is not this one). */
    fun day(date: LocalDateTime, now: LocalDateTime, locale: Locale, today: String, yesterday: String): String {
        val d = date.toLocalDate(); val n = now.toLocalDate()
        return when {
            d == n -> today
            d == n.minusDays(1) -> yesterday
            d.year == n.year -> d.format(DateTimeFormatter.ofPattern("d MMM", locale))
            else -> d.format(DateTimeFormatter.ofPattern("d MMM yyyy", locale))
        }
    }

    fun month(date: LocalDateTime, now: LocalDateTime, locale: Locale, thisMonth: String): String {
        if (YearMonth.from(date) == YearMonth.from(now)) return thisMonth
        return if (date.year == now.year) date.format(DateTimeFormatter.ofPattern("LLLL", locale)) else date.format(DateTimeFormatter.ofPattern("LLLL yyyy", locale))
    }

    /** Transfers grouped under a month title, newest group first. */
    fun grouped(transfers: List<TransferItem>, now: LocalDateTime, locale: Locale, thisMonth: String): List<Pair<String, List<TransferItem>>> {
        val groups = linkedMapOf<String, MutableList<TransferItem>>()
        for (t in transfers) groups.getOrPut(month(t.createdAt, now, locale, thisMonth)) { mutableListOf() }.add(t)
        return groups.map { it.key to it.value }
    }

    /** What went out and what arrived this month, leaving out anything that came back. */
    fun summary(transfers: List<TransferItem>, now: LocalDateTime): Pair<Money, Money> {
        val month = YearMonth.from(now)
        val live = transfers.filter { YearMonth.from(it.createdAt) == month && it.tone != TransferTone.Failed }
        return Money.eur(live.sumOf { it.send.minorUnits }) to Money(live.sumOf { it.receive.minorUnits }, "ETB")
    }
}
