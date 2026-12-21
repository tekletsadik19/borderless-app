package com.borderless.android.savings

import com.borderless.android.home.Money
import com.borderless.android.net.ApiException
import com.borderless.android.net.bearer
import com.borderless.android.net.connectClient
import com.borderless.android.net.orThrow
import com.borderless.common.v1.money
import com.borderless.savings.v1.MoveStatus
import com.borderless.savings.v1.SavingsServiceClient
import com.borderless.savings.v1.getSavingsRequest
import com.borderless.savings.v1.moveToSavingsRequest
import com.borderless.savings.v1.withdrawFromSavingsRequest
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneOffset

/**
 * The real `savings.v1.SavingsService` (iOS `RealSavingsClient`). The service posts the wallet side of a move itself
 * (it writes the same ledger account), so [movesWalletItself] tells the model not to debit or refund the wallet again.
 */
class ConnectSavingsClient(host: String, private val token: suspend () -> String) : SavingsRepository {
    private val api = SavingsServiceClient(connectClient(host))

    override val movesWalletItself get() = true

    override suspend fun overview(): SavingsOverview {
        val r = call { api.getSavings(getSavingsRequest { currencyCode = "EUR" }, bearer(token)).orThrow() }
        return SavingsOverview(
            balance = domain(r.balance),
            annualBasisPoints = r.annualBasisPoints,
            // A zero timestamp means the partner's rate could not be fetched.
            rateAsOf = if (r.rateAsOfUnix > 0) Instant.ofEpochSecond(r.rateAsOfUnix).atZone(ZoneOffset.UTC).toLocalDate() else null,
            earnedThisMonth = domain(r.earnedThisMonth),
            recentCredits = r.recentCreditsList.mapNotNull { c -> runCatching { YieldCredit(LocalDate.parse(c.date), domain(c.amount)) }.getOrNull() },
        )
    }

    override suspend fun moveIn(money: Money, key: String): SavingsMoveResult {
        val r = call { api.moveToSavings(moveToSavingsRequest { idempotencyKey = key; amount = proto(money) }, bearer(token)).orThrow() }
        return result(r.status, r.savingsBalance, r.failureReason)
    }

    override suspend fun moveOut(money: Money, key: String): SavingsMoveResult {
        val r = call { api.withdrawFromSavings(withdrawFromSavingsRequest { idempotencyKey = key; amount = proto(money) }, bearer(token)).orThrow() }
        return result(r.status, r.savingsBalance, r.failureReason)
    }

    private suspend fun <T> call(block: suspend () -> T): T = try { block() } catch (e: ApiException) { throw SavingsException() }

    private fun result(status: MoveStatus, balance: com.borderless.common.v1.Money, reason: String) =
        SavingsMoveResult(domain(balance), if (status == MoveStatus.MOVE_STATUS_SETTLED) null else when (reason) {
            "INSUFFICIENT_FUNDS" -> SavingsFailure.InsufficientFunds
            "PARTNER_UNREACHABLE" -> SavingsFailure.PartnerUnavailable
            "DECLINED" -> SavingsFailure.Declined
            "ACCOUNT_FROZEN" -> SavingsFailure.Frozen
            else -> SavingsFailure.Other
        })

    private fun domain(m: com.borderless.common.v1.Money) = Money(m.minorUnits, m.currencyCode.ifEmpty { "EUR" })
    private fun proto(m: Money) = money { currencyCode = m.currency; minorUnits = m.minorUnits }
}
