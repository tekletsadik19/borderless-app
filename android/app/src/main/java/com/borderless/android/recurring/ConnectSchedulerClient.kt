package com.borderless.android.recurring

import com.borderless.android.home.Money
import com.borderless.android.net.ApiException
import com.borderless.android.net.bearer
import com.borderless.android.net.connectClient
import com.borderless.android.net.orThrow
import com.borderless.android.rates.RateAlert
import com.borderless.android.rates.RateAlertsRepository
import com.borderless.android.rates.RateHistory
import com.borderless.android.recipients.RecipientsRepository
import com.borderless.common.v1.money
import com.borderless.scheduler.v1.Frequency
import com.borderless.scheduler.v1.Plan
import com.borderless.scheduler.v1.PlanStatus
import com.borderless.scheduler.v1.SchedulerServiceClient
import com.borderless.scheduler.v1.cancelPlanRequest
import com.borderless.scheduler.v1.createPlanRequest
import com.borderless.scheduler.v1.createRateAlertRequest
import com.borderless.scheduler.v1.deleteRateAlertRequest
import com.borderless.scheduler.v1.listPlansRequest
import com.borderless.scheduler.v1.listRateAlertsRequest
import com.borderless.scheduler.v1.pausePlanRequest
import com.borderless.scheduler.v1.resumePlanRequest
import java.time.Instant
import java.time.LocalDateTime
import java.time.ZoneId
import java.util.UUID

/**
 * The real `scheduler.v1.SchedulerService`: standing sends and rate alerts (iOS has only stubs for both).
 * The service has no edit or skip call, so changing a plan creates the new one first and then cancels the old one,
 * and a plan that was never created is never half-cancelled.
 */
class ConnectSchedulerClient(
    host: String,
    private val token: suspend () -> String,
    private val recipients: RecipientsRepository,
    /** The live euro-to-birr rate, for the estimate shown next to a plan and for the rate alerts. */
    private val rate: suspend () -> Double,
    private val now: () -> LocalDateTime = { LocalDateTime.now(ZoneId.systemDefault()) },
) {
    private val api = SchedulerServiceClient(connectClient(host))

    val recurring: RecurringRepository = object : RecurringRepository {
        override suspend fun schedules(): List<RecurringSchedule> {
            val names = recipients.list().associate { it.id to it.displayName }
            val live = runCatching { rate() }.getOrDefault(0.0)
            return api.listPlans(listPlansRequest { }, bearer(token)).orThrow().plansList
                .filter { it.status != PlanStatus.PLAN_STATUS_CANCELLED }
                .mapNotNull { schedule(it, names[it.recipientId] ?: return@mapNotNull null, live) }
                .sortedBy { it.nextRun }
        }

        override suspend fun create(recipientId: String, recipientName: String, amount: Money, frequency: RecurringFrequency, key: String): RecurringSchedule {
            val live = runCatching { rate() }.getOrDefault(0.0)
            val plan = try {
                api.createPlan(createPlanRequest {
                    this.recipientId = recipientId; sendAmount = money { currencyCode = amount.currency; minorUnits = amount.minorUnits }
                    this.frequency = if (frequency is RecurringFrequency.Monthly) Frequency.FREQUENCY_MONTHLY else Frequency.FREQUENCY_WEEKLY
                    purpose = "family"; firstRunUnix = frequency.nextRun(now()).atZone(ZoneId.systemDefault()).toEpochSecond(); idempotencyKey = key
                }, bearer(token)).orThrow().plan
            } catch (e: ApiException) { throw RecurringException() }
            return schedule(plan, recipientName, live) ?: throw RecurringException()
        }

        private suspend fun find(id: String) = schedules().firstOrNull { it.id == id } ?: throw RecurringException()

        override suspend fun update(id: String, frequency: RecurringFrequency): RecurringSchedule {
            val old = find(id)
            val replacement = create(old.recipientId, old.recipientName, old.amount, frequency, UUID.randomUUID().toString())
            cancel(id)
            return replacement
        }

        override suspend fun setPaused(id: String, paused: Boolean): RecurringSchedule {
            val live = runCatching { rate() }.getOrDefault(0.0)
            val old = find(id)
            val plan = try {
                if (paused) api.pausePlan(pausePlanRequest { planId = id }, bearer(token)).orThrow().plan
                else api.resumePlan(resumePlanRequest { planId = id }, bearer(token)).orThrow().plan
            } catch (e: ApiException) { throw RecurringException() }
            return schedule(plan, old.recipientName, live) ?: throw RecurringException()
        }

        override suspend fun skipNext(id: String): RecurringSchedule {
            val old = find(id)
            // Start the replacement one period after the next run, then retire the old plan.
            val after = old.frequency.nextRun(old.nextRun)
            val plan = try {
                api.createPlan(createPlanRequest {
                    recipientId = old.recipientId; sendAmount = money { currencyCode = old.amount.currency; minorUnits = old.amount.minorUnits }
                    frequency = if (old.frequency is RecurringFrequency.Monthly) Frequency.FREQUENCY_MONTHLY else Frequency.FREQUENCY_WEEKLY
                    purpose = "family"; firstRunUnix = after.atZone(ZoneId.systemDefault()).toEpochSecond(); idempotencyKey = UUID.randomUUID().toString()
                }, bearer(token)).orThrow().plan
            } catch (e: ApiException) { throw RecurringException() }
            cancel(id)
            return schedule(plan, old.recipientName, runCatching { rate() }.getOrDefault(0.0)) ?: throw RecurringException()
        }

        override suspend fun cancel(id: String) {
            try { api.cancelPlan(cancelPlanRequest { planId = id }, bearer(token)).orThrow() } catch (e: ApiException) { throw RecurringException() }
        }
    }

    val rateAlerts: RateAlertsRepository = object : RateAlertsRepository {
        override suspend fun alerts(): List<RateAlert> {
            val live = rate()
            return api.listRateAlerts(listRateAlertsRequest { }, bearer(token)).orThrow().alertsList.map {
                RateAlert(it.alertId, "EUR", "ETB", it.targetRate, live, active = !it.fired)
            }
        }

        override suspend fun create(sendCurrency: String, receiveCurrency: String, targetRate: Double): RateAlert {
            val a = api.createRateAlert(createRateAlertRequest { this.targetRate = targetRate; notifyWhenAbove = true }, bearer(token)).orThrow().alert
            return RateAlert(a.alertId, "EUR", "ETB", a.targetRate, rate(), active = !a.fired)
        }

        override suspend fun update(id: String, targetRate: Double): RateAlert {
            val created = create("EUR", "ETB", targetRate)
            delete(id)
            return created
        }

        override suspend fun delete(id: String) { api.deleteRateAlert(deleteRateAlertRequest { alertId = id }, bearer(token)).orThrow() }

        /** The service keeps no rate history, so the chart has only today's rate and stays empty. */
        override suspend fun history(sendCurrency: String, receiveCurrency: String, days: Int): RateHistory {
            val live = rate()
            return RateHistory(listOf(live), live, live, live)
        }
    }

    private fun schedule(p: Plan, name: String, rate: Double): RecurringSchedule? {
        val next = LocalDateTime.ofInstant(Instant.ofEpochSecond(p.nextRunUnix), ZoneId.systemDefault())
        val frequency = if (p.frequency == Frequency.FREQUENCY_MONTHLY) RecurringFrequency.Monthly(next.dayOfMonth.coerceAtMost(28))
        else RecurringFrequency.Weekly(next.dayOfWeek.value % 7 + 1) // 1 is Sunday, as `java.util.Calendar`
        val amount = Money(p.sendAmount.minorUnits, p.sendAmount.currencyCode)
        return RecurringSchedule(
            p.planId, p.recipientId, name, amount, Money.etb(Math.round(amount.minorUnits * rate)), frequency,
            when (p.status) { PlanStatus.PLAN_STATUS_PAUSED -> ScheduleStatus.Paused; PlanStatus.PLAN_STATUS_CANCELLED -> ScheduleStatus.Cancelled; else -> ScheduleStatus.Active },
            next,
        )
    }
}
