package com.borderless.android.recurring

import com.borderless.android.home.Money
import com.borderless.android.wallet.Currency
import java.time.DayOfWeek
import java.time.LocalDate
import java.time.LocalDateTime
import java.time.LocalTime
import java.time.ZoneId
import java.time.temporal.TemporalAdjusters
import java.util.UUID
import kotlin.math.roundToLong
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

sealed interface RecurringFrequency {
    /** [weekday] follows `java.util.Calendar`: 1 is Sunday, as on iOS. */
    data class Weekly(val weekday: Int) : RecurringFrequency
    /** 1..28, so every month has the day. */
    data class Monthly(val day: Int) : RecurringFrequency

    /** The first run strictly after [after], at 09:00 local, a sensible hour for a reminder. */
    fun nextRun(after: LocalDateTime): LocalDateTime {
        val nine = LocalTime.of(9, 0)
        return when (this) {
            is Weekly -> {
                val dow = DayOfWeek.of(((weekday + 5) % 7) + 1) // 1=Sunday -> SUNDAY(7), 2 -> MONDAY(1)
                var d = after.toLocalDate().with(TemporalAdjusters.nextOrSame(dow))
                if (!LocalDateTime.of(d, nine).isAfter(after)) d = d.plusWeeks(1)
                LocalDateTime.of(d, nine)
            }
            is Monthly -> {
                var d = after.toLocalDate().withDayOfMonth(day.coerceIn(1, 28))
                if (!LocalDateTime.of(d, nine).isAfter(after)) d = d.plusMonths(1).withDayOfMonth(day.coerceIn(1, 28))
                LocalDateTime.of(d, nine)
            }
        }
    }
}

enum class ScheduleStatus { Active, Paused, Cancelled }

/** A standing instruction. The rate is set when each run happens, so [estimate] is only what the sender was shown. */
data class RecurringSchedule(
    val id: String, val recipientId: String, val recipientName: String,
    val amount: Money, val estimate: Money,
    val frequency: RecurringFrequency, val status: ScheduleStatus = ScheduleStatus.Active, val nextRun: LocalDateTime,
)

/** Where schedules live. The real one is a Connect client over the scheduler service. */
interface RecurringRepository {
    suspend fun schedules(): List<RecurringSchedule>
    /** Idempotent per [key]: a retry never creates a second schedule. */
    suspend fun create(recipientId: String, recipientName: String, amount: Money, frequency: RecurringFrequency, key: String): RecurringSchedule
    suspend fun update(id: String, frequency: RecurringFrequency): RecurringSchedule
    suspend fun setPaused(id: String, paused: Boolean): RecurringSchedule
    /** Passes over the next run once, then carries on. */
    suspend fun skipNext(id: String): RecurringSchedule
    suspend fun cancel(id: String)
}

class RecurringException : Exception()

/** Simulated scheduler (iOS `StubRecurringClient`). */
class PreviewRecurringRepository(
    seed: List<RecurringSchedule> = emptyList(),
    private val now: () -> LocalDateTime = { LocalDateTime.now(ZoneId.systemDefault()) },
) : RecurringRepository {
    private val items = seed.toMutableList()
    private val keys = mutableMapOf<String, String>()

    override suspend fun schedules() = items.filter { it.status != ScheduleStatus.Cancelled }.sortedBy { it.nextRun }

    override suspend fun create(recipientId: String, recipientName: String, amount: Money, frequency: RecurringFrequency, key: String): RecurringSchedule {
        keys[key]?.let { id -> items.firstOrNull { it.id == id }?.let { return it } }
        val rate = (Currency.of(amount.currency) ?: Currency.EUR).etbRate
        val item = RecurringSchedule(
            "rec-${items.size + 1}-${key.take(6)}", recipientId, recipientName, amount, Money.etb((amount.minorUnits * rate).roundToLong()),
            frequency, nextRun = frequency.nextRun(now()),
        )
        items += item; keys[key] = item.id
        return item
    }

    private fun index(id: String): Int {
        val i = items.indexOfFirst { it.id == id }
        if (i < 0 || items[i].status == ScheduleStatus.Cancelled) throw RecurringException()
        return i
    }

    private fun change(id: String, edit: (RecurringSchedule) -> RecurringSchedule): RecurringSchedule {
        val i = index(id); items[i] = edit(items[i]); return items[i]
    }

    override suspend fun update(id: String, frequency: RecurringFrequency) = change(id) { it.copy(frequency = frequency, nextRun = frequency.nextRun(now())) }
    override suspend fun setPaused(id: String, paused: Boolean) = change(id) {
        it.copy(status = if (paused) ScheduleStatus.Paused else ScheduleStatus.Active, nextRun = if (paused) it.nextRun else it.frequency.nextRun(now()))
    }
    override suspend fun skipNext(id: String) = change(id) { it.copy(nextRun = it.frequency.nextRun(it.nextRun)) }
    override suspend fun cancel(id: String) { change(id) { it.copy(status = ScheduleStatus.Cancelled) } }
}

data class RecurringState(val schedules: List<RecurringSchedule> = emptyList(), val loading: Boolean = false, val failed: Boolean = false)

class RecurringModel(private val repo: RecurringRepository, private val scope: CoroutineScope) {
    private val mutable = MutableStateFlow(RecurringState())
    val state: StateFlow<RecurringState> = mutable.asStateFlow()

    fun load() {
        mutable.update { it.copy(loading = true) }
        scope.launch {
            try { val list = repo.schedules(); mutable.update { it.copy(schedules = list, loading = false, failed = false) } }
            catch (e: CancellationException) { throw e } catch (_: Exception) { mutable.update { it.copy(loading = false, failed = true) } }
        }
    }

    private fun run(work: suspend () -> Unit) {
        scope.launch {
            try { work(); load() } catch (e: CancellationException) { throw e } catch (_: Exception) { mutable.update { it.copy(failed = true) } }
        }
    }

    /** [key] makes a double tap on Save create one schedule, not two. Returns whether it worked. */
    suspend fun create(recipientId: String, recipientName: String, amount: Money, frequency: RecurringFrequency, key: String = UUID.randomUUID().toString()): Boolean =
        try { repo.create(recipientId, recipientName, amount, frequency, key); load(); true } catch (e: CancellationException) { throw e } catch (_: Exception) { false }

    fun update(s: RecurringSchedule, frequency: RecurringFrequency) = run { repo.update(s.id, frequency) }
    fun setPaused(s: RecurringSchedule, paused: Boolean) = run { repo.setPaused(s.id, paused) }
    fun skipNext(s: RecurringSchedule) = run { repo.skipNext(s.id) }
    fun cancel(s: RecurringSchedule) = run { repo.cancel(s.id) }
}

/** "Repeat this transfer": the person and whole-euro amount of a past send, to start a schedule from (iOS `prefill`). */
data class RecurringPrefill(val recipientName: String, val euros: Long) {
    companion object {
        fun from(recipientName: String, send: com.borderless.android.home.Money) = RecurringPrefill(recipientName, send.minorUnits / 100)
    }
}
