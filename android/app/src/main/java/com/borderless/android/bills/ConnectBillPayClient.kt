package com.borderless.android.bills

import com.borderless.android.home.Money
import com.borderless.android.net.ApiException
import com.borderless.android.net.bearer
import com.borderless.android.net.connectClient
import com.borderless.android.net.orThrow
import com.borderless.android.wallet.Currency
import com.borderless.billpay.v1.BillPayServiceClient
import com.borderless.billpay.v1.Category
import com.borderless.billpay.v1.PaymentStatus
import com.borderless.billpay.v1.confirmNameRequest
import com.borderless.billpay.v1.listBillersRequest
import com.borderless.billpay.v1.payBillRequest
import com.borderless.billpay.v1.quoteBillRequest
import com.borderless.common.v1.money
import com.connectrpc.Code
import java.time.Instant
import java.time.ZoneId

/**
 * The real `billpay.v1.BillPayService`. The service takes the euros from the wallet itself, pays the biller and
 * books the ledger, so [movesWalletItself] is true and the app never debits or refunds on its own.
 */
class ConnectBillPayClient(host: String, private val token: suspend () -> String) : BillPayRepository {
    private val api = BillPayServiceClient(connectClient(host))
    override val movesWalletItself get() = true

    override suspend fun billers(): List<Biller> =
        api.listBillers(listBillersRequest { }, bearer(token)).orThrow().billersList.map {
            Biller(it.billerId, it.name, category(it.category), it.referenceLabel)
        }

    override suspend fun confirmName(biller: Biller, reference: String): String = try {
        api.confirmName(confirmNameRequest { billerId = biller.id; this.reference = reference }, bearer(token)).orThrow().confirmedName
    } catch (e: ApiException) {
        throw if (e.code == Code.NOT_FOUND || e.code == Code.INVALID_ARGUMENT) BillException(BillError.ReferenceNotFound) else e
    }

    override suspend fun quote(amount: Money, from: Currency): BillQuote {
        val q = try { api.quoteBill(quoteBillRequest { billerId = ""; this.amount = proto(amount) }, bearer(token)).orThrow() } catch (e: ApiException) {
            throw if (e.code == Code.INVALID_ARGUMENT) BillException(BillError.AmountTooSmall) else e
        }
        return BillQuote(domain(q.amount), domain(q.fee), domain(q.pay))
    }

    override suspend fun pay(biller: Biller, reference: String, confirmedName: String, quote: BillQuote, key: String): BillReceipt {
        val r = try {
            api.payBill(payBillRequest {
                idempotencyKey = key; billerId = biller.id; this.reference = reference; this.confirmedName = confirmedName
                amount = proto(quote.amount); maxPay = proto(quote.pay)
            }, bearer(token)).orThrow().receipt
        } catch (e: ApiException) {
            throw when (e.code) {
                Code.PERMISSION_DENIED -> BillException(BillError.AccountFrozen)
                Code.INVALID_ARGUMENT -> BillException(BillError.AmountTooSmall)
                else -> e
            }
        }
        if (r.status != PaymentStatus.PAYMENT_STATUS_PAID) throw BillException(BillError.AmountTooSmall.takeIf { r.failureReason == "AMOUNT_TOO_SMALL" } ?: BillError.ReferenceNotFound)
        return BillReceipt(
            r.receiptId, r.billerName, category(r.category), r.reference, r.confirmedName, domain(r.amount), domain(r.paid),
            java.time.LocalDateTime.ofInstant(Instant.ofEpochSecond(r.createdAtUnix), ZoneId.systemDefault()), r.voucherCode.ifEmpty { null },
        )
    }

    private fun category(c: Category) = when (c) {
        Category.CATEGORY_SCHOOL -> BillCategory.School
        Category.CATEGORY_MEDICAL -> BillCategory.Medical
        Category.CATEGORY_AIRTIME -> BillCategory.Airtime
        Category.CATEGORY_VOUCHER -> BillCategory.Voucher
        else -> BillCategory.Utilities
    }
    private fun domain(m: com.borderless.common.v1.Money) = Money(m.minorUnits, m.currencyCode)
    private fun proto(m: Money) = money { currencyCode = m.currency; minorUnits = m.minorUnits }
}
