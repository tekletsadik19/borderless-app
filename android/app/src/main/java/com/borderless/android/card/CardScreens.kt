package com.borderless.android.card

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.borderless.android.R
import com.borderless.android.design.BFlow
import com.borderless.android.design.BRadius
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.Ph
import com.borderless.android.design.PhIcon
import com.borderless.android.design.PhWeight
import com.borderless.android.design.PrimaryButton
import com.borderless.android.design.Spinner
import com.borderless.android.design.bType
import com.borderless.android.design.pressable
import com.borderless.android.services.ServiceDivider
import com.borderless.android.services.ServiceEmpty
import com.borderless.android.services.ServiceGroup
import com.borderless.android.services.ServicePage
import com.borderless.android.services.ServiceTile
import com.borderless.android.wallet.Currency
import com.borderless.android.wallet.WalletRepository
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

private fun initials(name: String) = name.split(' ').take(2).mapNotNull { it.firstOrNull() }.joinToString("").uppercase()

/** The Borderless Card: spends straight from a wallet balance (iOS `CardView`). */
@Composable
fun CardFlow(repo: CardRepository, wallet: WalletRepository, onDismiss: () -> Unit) {
    val scope = rememberCoroutineScope()
    val balances by wallet.balances.collectAsState()
    val model = remember { CardModel(repo, { balances.entries.firstOrNull { it.value > 0 }?.key ?: Currency.EUR }, scope).also { it.load() } }
    val s by model.state.collectAsState()
    val card = s.card
    BFlow(onDismiss) { close ->
        ServicePage(
            title = stringResource(R.string.card),
            subtitle = if (card == null) stringResource(R.string.spend_straight_from_your_wallet_balance) else null,
            onBack = close,
            footer = if (card == null && !s.loading) ({ PrimaryButton(stringResource(R.string.get_the_card), onClick = model::issue) }) else null,
        ) {
            when {
                card != null -> { CardArt(card); Actions(card, model); Activity(s.transactions) }
                s.loading -> Box(Modifier.fillMaxWidth().heightIn(min = 200.dp), contentAlignment = Alignment.Center) { Spinner() }
                else -> ServiceEmpty(PhIcon.creditCard, stringResource(R.string.get_your_borderless_card), stringResource(R.string.no_monthly_fee_pay_in_shops_and_online_f))
            }
        }
    }
}

/** Deep navy with a single soft highlight; only what a real card has (iOS `cardArt`). */
@Composable
private fun CardArt(card: BorderlessCard) {
    val frozen = card.isFrozen
    val colors = if (frozen) listOf(Color(0xFF6B7587), Color(0xFF4A5261)) else listOf(Color(0xFF124DB8), Color(0xFF052166))
    val description = stringResource(R.string.borderless_card_ending, card.last4, if (frozen) stringResource(R.string.frozen) else "active")
    Box(
        Modifier.fillMaxWidth().aspectRatio(1.586f).clip(RoundedCornerShape(BRadius.lg)).background(Brush.linearGradient(colors))
            .background(Brush.linearGradient(listOf(Color.White.copy(alpha = 0.14f), Color.Transparent), end = androidx.compose.ui.geometry.Offset(400f, 400f)))
            .clearAndSetSemantics { contentDescription = description },
    ) {
        Column(Modifier.matchParentSize().padding(BSpacing.lg), verticalArrangement = Arrangement.SpaceBetween) {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Text(stringResource(R.string.borderless), style = bType(BTypography.headline), color = Color.White)
                Box(Modifier.weight(1f))
                Text(card.currency.code, style = bType(BTypography.caption, FontWeight.SemiBold), color = Color.White.copy(alpha = 0.75f))
            }
            Chip()
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                Row(Modifier.padding(bottom = 9.dp), horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                    repeat(4) { Box(Modifier.size(6.dp).clip(CircleShape).background(Color.White.copy(alpha = 0.85f))) }
                }
                Text(card.last4, style = bType(BTypography.title).copy(fontFeatureSettings = "tnum"), color = Color.White)
                Box(Modifier.weight(1f))
                Text("%02d/%02d".format(card.expiryMonth, card.expiryYear % 100), style = bType(BTypography.callout).copy(fontFeatureSettings = "tnum"), color = Color.White.copy(alpha = 0.75f))
            }
        }
        if (frozen) Row(
            Modifier.align(Alignment.Center).heightIn(min = 36.dp).clip(CircleShape).background(Color.Black.copy(alpha = 0.35f)).padding(horizontal = BSpacing.sm),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Ph(PhIcon.lock, PhWeight.Fill, 14.dp, Color.White)
            Text(stringResource(R.string.frozen), style = bType(BTypography.callout, FontWeight.SemiBold), color = Color.White)
        }
    }
}

@Composable
private fun Chip() {
    val line = Color.Black.copy(alpha = 0.18f)
    Box(
        Modifier.size(width = 44.dp, height = 33.dp).clip(RoundedCornerShape(7.dp)).background(Brush.linearGradient(listOf(Color(0xFFEDCC85), Color(0xFFC7A154)))),
        contentAlignment = Alignment.Center,
    ) {
        Box(Modifier.fillMaxWidth().size(1.dp).background(line))
        Box(Modifier.width(1.dp).size(width = 1.dp, height = 33.dp).background(line))
        Box(Modifier.size(width = 20.dp, height = 16.dp).clip(RoundedCornerShape(4.dp)).background(Color.Transparent).semantics { })
    }
}

@Composable
private fun Actions(card: BorderlessCard, model: CardModel) {
    val c = BTheme.colors
    ServiceGroup {
        ActionRow(
            if (card.isFrozen) stringResource(R.string.unfreeze_card) else stringResource(R.string.freeze_card),
            if (card.isFrozen) stringResource(R.string.turn_it_back_on_for_payments) else stringResource(R.string.pause_payments_instantly),
            PhIcon.lock, if (card.isFrozen) c.accent else c.textPrimary, enabled = true,
        ) { model.setFrozen(!card.isFrozen) }
        ServiceDivider(72.dp)
        ActionRow(stringResource(R.string.make_a_test_purchase), stringResource(R.string.see_how_a_payment_shows_up_here), PhIcon.creditCard, c.accent, enabled = !card.isFrozen, onClick = model::simulatePurchase)
    }
}

@Composable
private fun ActionRow(title: String, detail: String, icon: PhIcon, tint: Color, enabled: Boolean, onClick: () -> Unit) {
    val c = BTheme.colors
    Row(
        Modifier.fillMaxWidth().heightIn(min = 68.dp).alpha(if (enabled) 1f else 0.4f).then(if (enabled) Modifier.pressable(onClick, Role.Button) else Modifier).padding(horizontal = BSpacing.sm),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm),
    ) {
        Box(Modifier.size(40.dp).clip(CircleShape).background(tint.copy(alpha = 0.1f)), contentAlignment = Alignment.Center) { Ph(icon, PhWeight.Fill, 18.dp, tint) }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(title, style = bType(BTypography.headline), color = c.textPrimary)
            Text(detail, style = bType(BTypography.caption), color = c.textSecondary)
        }
        Ph(PhIcon.caretRight, PhWeight.Bold, 12.dp, c.textSecondary.copy(alpha = 0.6f))
    }
}

@Composable
private fun Activity(transactions: List<CardTransaction>) {
    val c = BTheme.colors
    val locale = LocalConfiguration.current.locales[0]
    val date = remember(locale) { DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM).withLocale(locale) }
    Column(verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
        Text(stringResource(R.string.card_activity), style = bType(BTypography.headline), color = c.textPrimary)
        if (transactions.isEmpty()) {
            Text(stringResource(R.string.your_purchases_show_up_here_the_moment_t), style = bType(BTypography.callout), color = c.textSecondary)
        } else ServiceGroup {
            transactions.forEachIndexed { i, t ->
                Row(
                    Modifier.fillMaxWidth().heightIn(min = 64.dp).padding(horizontal = BSpacing.sm).semantics(mergeDescendants = true) {},
                    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm),
                ) {
                    ServiceTile(initials(t.merchant), 40.dp)
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        Text(t.merchant, style = bType(BTypography.callout, FontWeight.SemiBold), color = c.textPrimary)
                        Text(t.date.format(date), style = bType(BTypography.caption), color = c.textSecondary)
                    }
                    Text("-" + t.money.formatted(locale), style = bType(BTypography.callout, FontWeight.SemiBold).copy(fontFeatureSettings = "tnum"), color = c.textPrimary)
                }
                if (i != transactions.lastIndex) ServiceDivider(64.dp)
            }
        }
    }
}
