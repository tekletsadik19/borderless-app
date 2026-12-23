package com.borderless.android.bills

import android.content.Intent
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.borderless.android.R
import com.borderless.android.design.BFlow
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.Ph
import com.borderless.android.design.PhIcon
import com.borderless.android.design.PhWeight
import com.borderless.android.design.PrimaryButton
import com.borderless.android.design.SearchField
import com.borderless.android.design.Spinner
import com.borderless.android.design.SuccessBadge
import com.borderless.android.design.bType
import com.borderless.android.design.pressable
import com.borderless.android.services.ServiceAmountField
import com.borderless.android.services.ServiceChip
import com.borderless.android.services.ServiceDivider
import com.borderless.android.services.ServiceEmpty
import com.borderless.android.services.ServiceField
import com.borderless.android.services.ServiceGroup
import com.borderless.android.services.ServiceHairline
import com.borderless.android.services.ServicePage
import com.borderless.android.services.ServiceSummaryCard
import com.borderless.android.services.ServiceSummaryLine
import com.borderless.android.services.ServiceTile
import com.borderless.android.wallet.Currency
import com.borderless.android.wallet.WalletRepository
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import androidx.compose.ui.text.font.FontWeight

private fun initials(name: String) = name.split(' ').take(2).mapNotNull { it.firstOrNull() }.joinToString("").uppercase()

@Composable
private fun categoryTitle(c: BillCategory) = when (c) {
    BillCategory.School -> stringResource(R.string.school_fees)
    BillCategory.Medical -> stringResource(R.string.medical)
    BillCategory.Utilities -> stringResource(R.string.utilities)
    BillCategory.Airtime -> stringResource(R.string.airtime)
    BillCategory.Voucher -> stringResource(R.string.gift_vouchers)
}

/** Pay a bill: the biller confirms who the account belongs to before any money moves (iOS `BillPayView`). */
@Composable
fun BillPayFlow(repo: BillPayRepository, wallet: WalletRepository, frozen: Boolean, onDismiss: () -> Unit) {
    val scope = rememberCoroutineScope()
    val balances by wallet.balances.collectAsState()
    val balance = balances[Currency.EUR] ?: 0
    val model = remember { BillPayModel(repo, wallet, balance, scope).also { it.load() } }
    val s by model.state.collectAsState()
    val locale = LocalConfiguration.current.locales[0]
    BFlow(onDismiss) { close ->
        when (s.phase) {
            BillPhase.Directory -> Directory(model, s, close)
            BillPhase.Reference -> Reference(model, s)
            BillPhase.Amount -> Amount(model, s, balance, frozen, locale)
            BillPhase.Paying -> Column(Modifier.fillMaxSize().background(BTheme.colors.background), verticalArrangement = Arrangement.spacedBy(BSpacing.md, Alignment.CenterVertically), horizontalAlignment = Alignment.CenterHorizontally) {
                Spinner()
                Text(stringResource(R.string.paying), style = bType(BTypography.headline), color = BTheme.colors.textPrimary)
                Text(stringResource(R.string.please_stay_on_this_screen), style = bType(BTypography.callout), color = BTheme.colors.textSecondary)
            }
            BillPhase.Receipt -> Receipt(s.receipt!!, locale, close)
            BillPhase.Failed -> ServicePage(
                stringResource(R.string.nothing_was_paid), onBack = model::back, backIcon = PhIcon.caretLeft,
                subtitle = if (s.message == BillMessage.CouldNotTake) stringResource(R.string.we_couldn_t_take_that_from_your_balance) else stringResource(R.string.the_payment_didn_t_go_through_your_balan),
                footer = { PrimaryButton(stringResource(R.string.back), onClick = model::back) },
            ) { ServiceEmpty(PhIcon.warningCircle, stringResource(R.string.your_money_is_safe), stringResource(R.string.nothing_left_your_balance)) }
        }
    }
}

@Composable
private fun Directory(model: BillPayModel, s: BillState, close: () -> Unit) {
    val c = BTheme.colors
    ServicePage(stringResource(R.string.pay_a_bill), onBack = close, subtitle = stringResource(R.string.pay_it_directly_so_you_know_exactly_what)) {
        SearchField(s.search, model::setSearch, stringResource(R.string.search_billers))
        Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            ServiceChip(stringResource(R.string.all), s.category == null) { model.setCategory(null) }
            s.categories.forEach { cat -> ServiceChip(categoryTitle(cat), s.category == cat) { model.setCategory(cat) } }
        }
        when {
            s.billers.isEmpty() -> ServiceEmpty(PhIcon.fileText, stringResource(R.string.no_billers_yet), stringResource(R.string.no_billers_are_available_right_now))
            s.visible.isEmpty() -> ServiceEmpty(PhIcon.magnifyingGlass, stringResource(R.string.no_match), stringResource(R.string.try_another_name_or_category))
            else -> ServiceGroup {
                s.visible.forEachIndexed { i, b ->
                    Row(
                        Modifier.fillMaxWidth().heightIn(min = 68.dp).pressable({ model.choose(b) }, Role.Button).padding(horizontal = BSpacing.sm),
                        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm),
                    ) {
                        ServiceTile(initials(b.name), round = false)
                        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                            Text(b.name, style = bType(BTypography.headline), color = c.textPrimary)
                            Text(categoryTitle(b.category), style = bType(BTypography.caption), color = c.textSecondary)
                        }
                        Ph(PhIcon.caretRight, PhWeight.Bold, 12.dp, c.textSecondary.copy(alpha = 0.6f))
                    }
                    if (i != s.visible.lastIndex) ServiceDivider()
                }
            }
        }
    }
}

@Composable
private fun Reference(model: BillPayModel, s: BillState) {
    val c = BTheme.colors
    ServicePage(
        s.biller?.name.orEmpty(), onBack = model::back, backIcon = PhIcon.caretLeft, subtitle = stringResource(R.string.we_check_the_name_on_the_account_before_2),
        footer = {
            if (s.confirmedName != null) PrimaryButton(stringResource(R.string.yes_that_s_right), onClick = model::continueToAmount)
            else PrimaryButton(stringResource(R.string.check_name), enabled = s.reference.count(Char::isDigit) >= 6 && !s.checking, loading = s.checking, onClick = model::confirmReference)
        },
    ) {
        ServiceField(s.biller?.referenceLabel.orEmpty(), stringResource(R.string.number), s.reference, model::setReference, KeyboardType.Number, monospaced = true)
        if (s.referenceError) Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs), verticalAlignment = Alignment.Top) {
            Box(Modifier.padding(top = 2.dp)) { Ph(PhIcon.warningCircle, PhWeight.Bold, 16.dp, c.danger) }
            Text(stringResource(R.string.we_couldn_t_find_that_number_check_it_wi), style = bType(BTypography.callout), color = c.danger)
        }
        s.confirmedName?.let { name ->
            ServiceSummaryCard {
                Row(Modifier.semantics(mergeDescendants = true) {}, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
                    Box(Modifier.size(44.dp).clip(CircleShape).background(c.success.copy(alpha = 0.12f)), contentAlignment = Alignment.Center) { Ph(PhIcon.shieldCheck, PhWeight.Fill, 22.dp, c.success) }
                    Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        Text(stringResource(R.string.the_account_is_in_the_name_of), style = bType(BTypography.caption), color = c.textSecondary)
                        Text(name, style = bType(BTypography.headline), color = c.textPrimary)
                    }
                }
                Text(stringResource(R.string.only_continue_if_this_is_who_you_mean_to), style = bType(BTypography.callout), color = c.textSecondary)
            }
        }
    }
}

@Composable
private fun Amount(model: BillPayModel, s: BillState, balance: Long, frozen: Boolean, locale: java.util.Locale) {
    val c = BTheme.colors
    val quote = model.quote(s)
    ServicePage(
        stringResource(R.string.how_much), onBack = model::back, backIcon = PhIcon.caretLeft, subtitle = stringResource(R.string.to, s.confirmedName.orEmpty(), s.biller?.name.orEmpty()),
        footer = {
            Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs), horizontalAlignment = Alignment.CenterHorizontally) {
                if (frozen) Text(stringResource(R.string.your_account_is_frozen), style = bType(BTypography.caption), color = c.danger)
                PrimaryButton(if (s.isVoucher) stringResource(R.string.buy_voucher) else stringResource(R.string.pay_bill), enabled = !frozen && model.canPay(s), onClick = model::pay)
            }
        },
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            ServiceAmountField("ETB", "0", s.amountText, model::setAmount, maxDigits = 6)
            Text(stringResource(R.string.amount_in_birr), style = bType(BTypography.caption), color = c.textSecondary)
        }
        if (s.amount.minorUnits > 0) {
            ServiceSummaryCard {
                ServiceSummaryLine(stringResource(R.string.bill_amount), quote.amount.formatted(locale))
                ServiceSummaryLine(stringResource(R.string.fee), quote.fee.formatted(locale))
                ServiceHairline()
                ServiceSummaryLine(stringResource(R.string.you_pay), quote.pay.formatted(locale), emphasized = true)
                ServiceSummaryLine(stringResource(R.string.paid_from), stringResource(R.string.your_euro_balance))
            }
            if (quote.pay.minorUnits > balance) Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs), verticalAlignment = Alignment.Top) {
                Box(Modifier.padding(top = 2.dp)) { Ph(PhIcon.warningCircle, PhWeight.Bold, 16.dp, c.danger) }
                Text(stringResource(R.string.your_euro_balance_doesn_t_cover_this_add), style = bType(BTypography.callout), color = c.danger)
            }
        }
    }
}

@Composable
private fun Receipt(r: BillReceipt, locale: java.util.Locale, close: () -> Unit) {
    val c = BTheme.colors
    val context = LocalContext.current
    val date = remember(locale) { DateTimeFormatter.ofLocalizedDateTime(FormatStyle.LONG, FormatStyle.SHORT).withLocale(locale) }
    ServicePage(
        if (r.category == BillCategory.Voucher) stringResource(R.string.voucher_ready) else stringResource(R.string.bill_paid), onBack = close,
        subtitle = stringResource(R.string.to_2, r.amount.formatted(locale), r.billerName), footer = { PrimaryButton(stringResource(R.string.done), onClick = close) },
    ) {
        Box(Modifier.fillMaxWidth().padding(vertical = BSpacing.xs), contentAlignment = Alignment.Center) { SuccessBadge(72.dp) }
        ServiceSummaryCard {
            ServiceSummaryLine(stringResource(R.string.paid_to), r.billerName)
            ServiceSummaryLine(stringResource(R.string.account), r.confirmedName)
            ServiceSummaryLine(stringResource(R.string.reference), r.reference)
            ServiceSummaryLine(stringResource(R.string.amount), r.amount.formatted(locale))
            ServiceHairline()
            ServiceSummaryLine(stringResource(R.string.you_paid), r.paid.formatted(locale), emphasized = true)
            ServiceSummaryLine(stringResource(R.string.date), r.date.format(date))
        }
        r.voucherCode?.let { code ->
            val message = stringResource(R.string.your_borderless_gift_voucher_code, code)
            ServiceSummaryCard {
                Text(stringResource(R.string.redemption_code), style = bType(BTypography.caption), color = c.textSecondary)
                Text(code, style = bType(BTypography.title).copy(fontFeatureSettings = "tnum"), color = c.textPrimary)
                Row(
                    Modifier.heightIn(min = 44.dp).pressable({
                        context.startActivity(Intent.createChooser(Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, message), null))
                    }, Role.Button),
                    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.xs),
                ) {
                    Ph(PhIcon.navigationArrow, PhWeight.Regular, 18.dp, c.accent)
                    Text(stringResource(R.string.share_the_code), style = bType(BTypography.headline), color = c.accent)
                }
            }
        }
    }
}
