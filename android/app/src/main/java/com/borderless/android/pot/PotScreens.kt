package com.borderless.android.pot

import android.content.Intent
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.borderless.android.R
import com.borderless.android.design.BFlow
import com.borderless.android.design.BGradient
import com.borderless.android.design.BRadius
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BSwitch
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.ButtonStyle
import com.borderless.android.design.Ph
import com.borderless.android.design.PhIcon
import com.borderless.android.design.PhWeight
import com.borderless.android.design.PrimaryButton
import com.borderless.android.design.Spinner
import com.borderless.android.design.bType
import com.borderless.android.design.pressable
import com.borderless.android.services.ServiceAmountField
import com.borderless.android.services.ServiceDivider
import com.borderless.android.services.ServiceEmpty
import com.borderless.android.services.ServiceField
import com.borderless.android.services.ServiceGroup
import com.borderless.android.services.ServicePage
import com.borderless.android.services.ServiceTile
import com.borderless.android.wallet.Currency
import com.borderless.android.wallet.WalletRepository
import java.time.LocalDate
import java.time.format.DateTimeFormatter
import java.util.Locale
import kotlinx.coroutines.launch

private fun initials(name: String) = name.split(' ').take(2).mapNotNull { it.firstOrNull() }.joinToString("").uppercase()

/** Family pot: one shared balance for a parent, with every contribution and payout visible to every member (iOS `FamilyPotView`). */
@Composable
fun FamilyPotFlow(repo: FamilyPotRepository, wallet: WalletRepository, onDismiss: () -> Unit) {
    val scope = rememberCoroutineScope()
    val model = remember { PotModel(repo, wallet, scope).also { it.load() } }
    val s by model.state.collectAsState()
    var amountPage by rememberSaveable { mutableStateOf<String?>(null) }
    var inviting by rememberSaveable { mutableStateOf(false) }
    val pot = s.pot
    BFlow(onDismiss) { close ->
        when {
            pot != null -> PotContent(pot, s, model, close, onAdd = { amountPage = "add" }, onSend = { amountPage = "send" }, onInvite = { inviting = true })
            s.loading -> ServicePage(title = stringResource(R.string.family_pot), onBack = close) { Box(Modifier.fillMaxWidth().heightIn(min = 200.dp), contentAlignment = Alignment.Center) { Spinner() } }
            else -> CreatePot(close) { name, who -> model.create(name, who) }
        }
    }
    amountPage?.let { kind ->
        val add = kind == "add"
        BFlow({ amountPage = null }) { close ->
            PotAmountPage(
                title = if (add) stringResource(R.string.add_to_the_pot) else stringResource(R.string.send_to, pot?.beneficiaryName.orEmpty()),
                subtitle = if (add) stringResource(R.string.everyone_in_the_pot_will_see_it) else stringResource(R.string.paid_out_from_the_pot_s_balance),
                cta = if (add) stringResource(R.string.add) else stringResource(R.string.send), onClose = close,
            ) { euros -> if (add) model.contribute(euros) else model.payOut(euros) }
        }
    }
    if (inviting) BFlow({ inviting = false }) { close -> PotInvitePage(pot?.inviteLink.orEmpty(), close) { name, role -> model.invite(name, role) } }
}

@Composable
private fun CreatePot(onClose: () -> Unit, onCreate: (String, String) -> Unit) {
    var name by rememberSaveable { mutableStateOf("") }
    var who by rememberSaveable { mutableStateOf("") }
    ServicePage(
        title = stringResource(R.string.family_pot), subtitle = stringResource(R.string.chip_in_together_for_someone_you_support), onBack = onClose,
        footer = { PrimaryButton(stringResource(R.string.create_pot), enabled = name.isNotBlank() && who.isNotBlank()) { onCreate(name, who) } },
    ) {
        ServiceEmpty(PhIcon.users, stringResource(R.string.one_shared_balance), stringResource(R.string.held_on_its_own_separate_from_anyone_s_m))
        ServiceField(stringResource(R.string.pot_name), stringResource(R.string.mom_s_care), name, { name = it })
        ServiceField(stringResource(R.string.who_it_is_for), stringResource(R.string.mom), who, { who = it })
    }
}

@Composable
private fun PotContent(pot: FamilyPot, s: PotState, model: PotModel, onClose: () -> Unit, onAdd: () -> Unit, onSend: () -> Unit, onInvite: () -> Unit) {
    val c = BTheme.colors
    val locale = LocalConfiguration.current.locales[0]
    ServicePage(
        title = pot.name, subtitle = stringResource(R.string.for_person, pot.beneficiaryName), onBack = onClose,
        footer = {
            Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
                Box(Modifier.weight(1f)) { PrimaryButton(stringResource(R.string.add_money), icon = PhIcon.plus, onClick = onAdd) }
                if (s.canWithdraw) Box(Modifier.weight(1f)) { PrimaryButton(stringResource(R.string.send_to, pot.beneficiaryName), style = ButtonStyle.Outline, icon = PhIcon.paperPlaneTilt, onClick = onSend) }
            }
        },
    ) {
        Column(
            Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.lg)).background(BGradient.hero(c)).padding(BSpacing.lg).semantics(mergeDescendants = true) {},
            verticalArrangement = Arrangement.spacedBy(BSpacing.xs),
        ) {
            Text(stringResource(R.string.in_the_pot), style = bType(BTypography.callout, FontWeight.SemiBold), color = c.onHeroMuted)
            Text(pot.balance.formatted(locale), style = bType(BTypography.display).copy(fontFeatureSettings = "tnum"), color = c.onHero, maxLines = 1)
            Text(stringResource(R.string.held_on_its_own_separate_from_anyone_s_b), style = bType(BTypography.caption), color = c.onHeroMuted)
        }
        s.message?.let { m ->
            Text(
                stringResource(when (m) {
                    PotMessage.CouldNotTake -> R.string.we_couldn_t_take_that_from_your_balance
                    PotMessage.PotRefused -> R.string.the_pot_didn_t_get_it_so_your_balance_is
                    PotMessage.PotTooSmall -> R.string.the_pot_doesn_t_hold_that_much
                    PotMessage.NoPermission -> R.string.you_don_t_have_permission_to_send_from_t
                }),
                style = bType(BTypography.callout), color = c.danger,
            )
        }
        if (!s.canWithdraw) Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs), verticalAlignment = Alignment.Top) {
            Box(Modifier.padding(top = 2.dp)) { Ph(PhIcon.lock, PhWeight.Fill, 14.dp, c.textSecondary) }
            Text(stringResource(R.string.you_can_add_money_only_members_with_perm), style = bType(BTypography.caption), color = c.textSecondary)
        }
        Members(pot, s, model, onInvite)
        Activity(pot, locale)
    }
}

@Composable
private fun Members(pot: FamilyPot, s: PotState, model: PotModel, onInvite: () -> Unit) {
    val c = BTheme.colors
    Column(verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(stringResource(R.string.members), style = bType(BTypography.headline), color = c.textPrimary, modifier = Modifier.weight(1f))
            if (s.isOwner) Row(Modifier.heightIn(min = 44.dp).pressable(onInvite), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                Ph(PhIcon.plus, PhWeight.Bold, 12.dp, c.accent)
                Text(stringResource(R.string.invite), style = bType(BTypography.callout, FontWeight.SemiBold), color = c.accent)
            }
        }
        ServiceGroup {
            pot.members.forEachIndexed { i, m ->
                var menu by remember { mutableStateOf(false) }
                Row(
                    Modifier.fillMaxWidth().heightIn(min = 68.dp).padding(horizontal = BSpacing.sm).semantics(mergeDescendants = true) {},
                    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm),
                ) {
                    ServiceTile(initials(m.name))
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        Text(m.name, style = bType(BTypography.headline), color = c.textPrimary)
                        Text(
                            stringResource(when (m.role) { PotRole.Owner -> R.string.owner; PotRole.Withdrawer -> R.string.can_send; PotRole.Contributor -> R.string.can_only_add_money }),
                            style = bType(BTypography.caption), color = c.textSecondary,
                        )
                    }
                    if (s.isOwner && m.role != PotRole.Owner) Box {
                        Box(Modifier.size(44.dp).pressable({ menu = true }), contentAlignment = Alignment.Center) { Ph(PhIcon.dotsThree, PhWeight.Bold, 18.dp, c.textSecondary, stringResource(R.string.change_what_they_can_do)) }
                        DropdownMenu(menu, { menu = false }) {
                            DropdownMenuItem({ Text(stringResource(R.string.can_send)) }, onClick = { menu = false; model.setRole(m, PotRole.Withdrawer) })
                            DropdownMenuItem({ Text(stringResource(R.string.can_only_add_money)) }, onClick = { menu = false; model.setRole(m, PotRole.Contributor) })
                        }
                    }
                }
                if (i < pot.members.lastIndex) ServiceDivider()
            }
        }
    }
}

@Composable
private fun Activity(pot: FamilyPot, locale: Locale) {
    val c = BTheme.colors
    Column(verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
        Text(stringResource(R.string.activity), style = bType(BTypography.headline), color = c.textPrimary)
        if (pot.entries.isEmpty()) ServiceEmpty(PhIcon.clock, stringResource(R.string.nothing_yet), stringResource(R.string.the_first_contribution_shows_up_here_for))
        else ServiceGroup {
            pot.entries.forEachIndexed { i, e ->
                val isIn = e.kind == PotEntryKind.Contribution
                val tint = if (isIn) c.success else c.accent
                Row(
                    Modifier.fillMaxWidth().heightIn(min = 64.dp).padding(horizontal = BSpacing.sm).semantics(mergeDescendants = true) {},
                    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm),
                ) {
                    Box(Modifier.size(40.dp).clip(CircleShape).background(tint.copy(alpha = 0.12f)), contentAlignment = Alignment.Center) { Ph(if (isIn) PhIcon.plus else PhIcon.paperPlaneTilt, PhWeight.Bold, 16.dp, tint) }
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        Text(
                            if (isIn) stringResource(R.string.added, e.memberName) else stringResource(R.string.sent_to, e.memberName, pot.beneficiaryName),
                            style = bType(BTypography.callout, FontWeight.SemiBold), color = c.textPrimary, maxLines = 2,
                        )
                        Text(dayLabel(e.date.toLocalDate(), locale), style = bType(BTypography.caption), color = c.textSecondary)
                    }
                    Text((if (isIn) "+" else "−") + e.money.formatted(locale), style = bType(BTypography.callout, FontWeight.SemiBold).copy(fontFeatureSettings = "tnum"), color = if (isIn) c.success else c.textPrimary)
                }
                if (i < pot.entries.lastIndex) ServiceDivider(64.dp)
            }
        }
    }
}

@Composable
private fun dayLabel(date: LocalDate, locale: Locale): String {
    val today = LocalDate.now()
    return when (date) {
        today -> stringResource(R.string.today)
        today.minusDays(1) -> stringResource(R.string.yesterday)
        else -> date.format(DateTimeFormatter.ofPattern(if (date.year == today.year) "d MMM" else "d MMM yyyy", locale))
    }
}

/** How much to add or send: the figure first, one button (iOS `PotAmountPage`). */
@Composable
private fun PotAmountPage(title: String, subtitle: String, cta: String, onClose: () -> Unit, onSubmit: suspend (Long) -> Boolean) {
    val c = BTheme.colors
    val scope = rememberCoroutineScope()
    var text by rememberSaveable { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    val euros = text.toLongOrNull() ?: 0
    ServicePage(
        title = title, subtitle = subtitle, onBack = onClose,
        footer = {
            PrimaryButton(cta, enabled = euros > 0 && !busy, loading = busy) {
                busy = true
                scope.launch { val ok = onSubmit(euros); busy = false; if (ok) onClose() }
            }
        },
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            ServiceAmountField("€", "0", text, { text = it })
            Text(stringResource(R.string.amount_in_euro), style = bType(BTypography.caption), color = c.textSecondary)
        }
        Row(horizontalArrangement = Arrangement.spacedBy(BSpacing.xs)) {
            Currency.EUR.presets.forEach { preset ->
                val on = text == preset.toString()
                Box(
                    Modifier.weight(1f).heightIn(min = 40.dp).clip(CircleShape).background(if (on) c.ink else c.surface).pressable({ text = preset.toString() }),
                    contentAlignment = Alignment.Center,
                ) { Text(java.text.NumberFormat.getIntegerInstance().format(preset), style = bType(BTypography.callout, FontWeight.SemiBold).copy(fontFeatureSettings = "tnum"), color = if (on) c.onInk else c.textPrimary) }
            }
        }
    }
}

@Composable
private fun PotInvitePage(link: String, onClose: () -> Unit, onInvite: (String, PotRole) -> Unit) {
    val c = BTheme.colors
    val context = LocalContext.current
    var name by rememberSaveable { mutableStateOf("") }
    var canSend by rememberSaveable { mutableStateOf(false) }
    ServicePage(
        title = stringResource(R.string.invite_family), subtitle = stringResource(R.string.they_ll_see_everything_that_goes_in_and), onBack = onClose,
        footer = { PrimaryButton(stringResource(R.string.add_member), enabled = name.isNotBlank()) { onInvite(name, if (canSend) PotRole.Withdrawer else PotRole.Contributor); onClose() } },
    ) {
        Row(
            Modifier.fillMaxWidth().heightIn(min = 64.dp).clip(RoundedCornerShape(BRadius.md)).background(c.surface).pressable({
                val send = Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, link)
                context.startActivity(Intent.createChooser(send, null))
            }).padding(horizontal = BSpacing.sm),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm),
        ) {
            Box(Modifier.size(40.dp).clip(CircleShape).background(c.accent.copy(alpha = 0.12f)), contentAlignment = Alignment.Center) { Ph(PhIcon.navigationArrow, PhWeight.Regular, 18.dp, c.accent) }
            Text(stringResource(R.string.share_invite_link), style = bType(BTypography.headline), color = c.textPrimary, modifier = Modifier.weight(1f))
            Ph(PhIcon.caretRight, PhWeight.Bold, 12.dp, c.textSecondary.copy(alpha = 0.6f))
        }
        ServiceField(stringResource(R.string.or_add_them_by_name), stringResource(R.string.their_name), name, { name = it })
        Row(
            Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(c.surface).padding(BSpacing.md),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm),
        ) {
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(stringResource(R.string.they_can_send_from_the_pot), style = bType(BTypography.headline), color = c.textPrimary)
                Text(stringResource(R.string.otherwise_they_can_only_add_money), style = bType(BTypography.caption), color = c.textSecondary)
            }
            BSwitch(canSend, { canSend = it }, stringResource(R.string.they_can_send_from_the_pot))
        }
    }
}
