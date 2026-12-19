package com.borderless.android.rates

import java.util.UUID
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

data class RateAlert(
    val id: String, val sendCurrency: String, val receiveCurrency: String,
    val targetRate: Double, val currentRate: Double, val active: Boolean,
) {
    /** The rate has been met or surpassed. */
    val triggered get() = currentRate >= targetRate
    val pairLabel get() = "$sendCurrency → $receiveCurrency"
}

data class RateHistory(val points: List<Double>, val low: Double, val high: Double, val current: Double)

interface RateAlertsRepository {
    suspend fun alerts(): List<RateAlert>
    suspend fun create(sendCurrency: String, receiveCurrency: String, targetRate: Double): RateAlert
    suspend fun update(id: String, targetRate: Double): RateAlert
    suspend fun delete(id: String)
    suspend fun history(sendCurrency: String, receiveCurrency: String, days: Int): RateHistory
}

/** Simulated rate-alerts service with a plausible EUR to ETB scenario (iOS `StubRateAlertsClient`). */
class PreviewRateAlertsRepository(private val latencyMs: Long = 300, private val failNext: () -> Boolean = { false }) : RateAlertsRepository {
    companion object { const val CURRENT_RATE = 165.0 }
    private val items = mutableListOf(
        RateAlert("alert-1", "EUR", "ETB", 170.0, CURRENT_RATE, true),
        RateAlert("alert-2", "EUR", "ETB", 160.0, CURRENT_RATE, false),
    )

    private suspend fun wait() { if (latencyMs > 0) delay(latencyMs); if (failNext()) throw IllegalStateException("offline") }

    override suspend fun alerts(): List<RateAlert> { wait(); return items.toList() }
    override suspend fun create(sendCurrency: String, receiveCurrency: String, targetRate: Double): RateAlert {
        wait(); return RateAlert("alert-${UUID.randomUUID().toString().take(6)}", sendCurrency, receiveCurrency, targetRate, CURRENT_RATE, true).also { items.add(0, it) }
    }
    override suspend fun update(id: String, targetRate: Double): RateAlert {
        wait()
        val i = items.indexOfFirst { it.id == id }.also { if (it < 0) throw IllegalStateException("gone") }
        return items[i].copy(targetRate = targetRate, active = true).also { items[i] = it }
    }
    override suspend fun delete(id: String) { wait(); items.removeAll { it.id == id } }
    override suspend fun history(sendCurrency: String, receiveCurrency: String, days: Int): RateHistory {
        wait()
        // A gentle wave, not random: the chart should look the same each visit.
        val points = (0 until days).map { CURRENT_RATE + 2.0 * Math.sin(it / 3.1) + 1.2 * Math.cos(it / 1.7) }
        return RateHistory(points, CURRENT_RATE - 5, CURRENT_RATE + 5, CURRENT_RATE)
    }
}

enum class RatesPhase { Loading, Loaded, Failed }

data class RateAlertsState(
    val phase: RatesPhase = RatesPhase.Loading,
    val alerts: List<RateAlert> = emptyList(),
    val history: RateHistory? = null,
    val editing: RateAlert? = null,
    val creating: Boolean = false,
    val targetText: String = "",
    val saveFailed: Boolean = false,
) {
    val currentRate get() = history?.current ?: alerts.firstOrNull()?.currentRate ?: PreviewRateAlertsRepository.CURRENT_RATE
    val parsedTarget get() = targetText.replace(',', '.').toDoubleOrNull()
    val canSave get() = (parsedTarget ?: 0.0) > 0.0
}

class RateAlertsModel(private val repo: RateAlertsRepository, private val scope: CoroutineScope) {
    private val mutable = MutableStateFlow(RateAlertsState())
    val state: StateFlow<RateAlertsState> = mutable.asStateFlow()

    fun load() {
        mutable.update { it.copy(phase = RatesPhase.Loading) }
        scope.launch {
            try {
                val a = async { repo.alerts() }; val h = async { repo.history("EUR", "ETB", 30) }
                val alerts = a.await(); val history = h.await()
                mutable.update { it.copy(phase = RatesPhase.Loaded, alerts = alerts, history = history) }
            } catch (e: CancellationException) { throw e } catch (_: Exception) { mutable.update { it.copy(phase = RatesPhase.Failed) } }
        }
    }

    fun startCreate() = mutable.update { it.copy(creating = true, editing = null, targetText = "", saveFailed = false) }
    fun startEdit(a: RateAlert) = mutable.update { it.copy(creating = true, editing = a, targetText = String.format(java.util.Locale.US, "%.1f", a.targetRate), saveFailed = false) }
    fun setTarget(text: String) = mutable.update { it.copy(targetText = text) }
    fun cancelEdit() = mutable.update { it.copy(creating = false, editing = null, targetText = "", saveFailed = false) }

    fun save() {
        val s = mutable.value; val target = s.parsedTarget ?: return
        scope.launch {
            try {
                val saved = s.editing?.let { repo.update(it.id, target) } ?: repo.create("EUR", "ETB", target)
                mutable.update { st ->
                    val list = if (st.alerts.any { it.id == saved.id }) st.alerts.map { if (it.id == saved.id) saved else it } else listOf(saved) + st.alerts
                    st.copy(alerts = list, creating = false, editing = null, targetText = "", saveFailed = false)
                }
            } catch (e: CancellationException) { throw e } catch (_: Exception) { mutable.update { it.copy(saveFailed = true) } }
        }
    }

    fun delete(a: RateAlert) {
        scope.launch {
            try { repo.delete(a.id); mutable.update { s -> s.copy(alerts = s.alerts.filter { it.id != a.id }) } }
            catch (e: CancellationException) { throw e } catch (_: Exception) { /* keep the alert in the list */ }
        }
    }
}
