package com.borderless.android.settings

import com.borderless.android.R
import com.borderless.android.design.resolve
import androidx.annotation.StringRes
import androidx.compose.ui.res.stringResource
import android.os.Build
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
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
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.fragment.app.FragmentActivity
import com.borderless.android.design.AppLanguage
import com.borderless.android.design.AppPrefs
import com.borderless.android.design.Appearance
import com.borderless.android.design.BRadius
import com.borderless.android.design.BDialog
import com.borderless.android.design.BPage
import com.borderless.android.design.BSize
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.ButtonStyle
import com.borderless.android.design.NumberPad
import com.borderless.android.design.Ph
import com.borderless.android.design.PhIcon
import com.borderless.android.design.PhWeight
import com.borderless.android.design.PinDots
import com.borderless.android.design.PrimaryButton
import com.borderless.android.design.bType
import com.borderless.android.design.pressable
import com.borderless.android.security.BiometricGate

data class SettingsProfile(val name: String, val phone: String?, val verification: VerificationStatus)

private sealed interface SettingsSheet {
    data object Language : SettingsSheet
    data object Appearance : SettingsSheet
    data object Notifications : SettingsSheet
    data object ScamTips : SettingsSheet
    data object Devices : SettingsSheet
    data object ChangePasscode : SettingsSheet
    data object ConfirmFreeze : SettingsSheet
    data object ConfirmSignOut : SettingsSheet
    data object Chat : SettingsSheet
    data object Premium : SettingsSheet
    data object Help : SettingsSheet
    data object Report : SettingsSheet
    data object RateWidget : SettingsSheet
    data object Invite : SettingsSheet
    data object Rewards : SettingsSheet
    data class ComingSoon(@StringRes val title: Int) : SettingsSheet
}

/** Settings, laid out the way iOS does: profile, plan, security, preferences, help, legal, about. */
@Composable
fun SettingsScreen(
    prefs: AppPrefs,
    profile: SettingsProfile,
    passcodes: PasscodeRepository,
    onSignOut: () -> Unit,
    onOpenProfile: () -> Unit = {},
    problemTransfers: List<com.borderless.android.help.ProblemTransfer> = emptyList(),
    support: com.borderless.android.help.SupportRepository = remember { com.borderless.android.help.PreviewSupportRepository() },
    /** The signed-in account's devices (real when signed in for real). */
    devices: TrustedDevicesRepository? = null,
    /** Signed in for real: features with no service behind them yet say so instead of showing made-up data. */
    live: Boolean = false,
    onComingSoon: (Int) -> Unit = {},
) {
    val c = BTheme.colors
    val context = LocalContext.current
    var sheet by remember { mutableStateOf<SettingsSheet?>(null) }
    val noBiometric = stringResource(R.string.set_up_a_fingerprint_or_face_unlock_in_y)
    val turnOnBiometric = stringResource(R.string.turn_on_biometric_unlock)
    var biometricNote by remember { mutableStateOf<String?>(null) }
    val version = remember {
        runCatching { context.packageManager.getPackageInfo(context.packageName, 0).let { "${it.versionName} (${it.longVersionCode})" } }.getOrDefault("1.0")
    }

    Column(
        Modifier.fillMaxSize().background(c.background).statusBarsPadding().verticalScroll(rememberScrollState())
            .padding(horizontal = BSpacing.lg).padding(bottom = BSpacing.xl),
        verticalArrangement = Arrangement.spacedBy(BSpacing.lg),
    ) {
        Text(stringResource(R.string.settings), style = bType(BTypography.largeTitle), color = c.textPrimary, modifier = Modifier.padding(top = BSpacing.xs))
        ProfileHeader(profile.name, profile.phone, profile.verification, onOpenProfile)

        if (!live) SettingsGroup(stringResource(R.string.plan)) {
            SettingsRow(PhIcon.star, stringResource(R.string.borderless_premium), stringResource(if (prefs.premium) R.string.premium else R.string.free), isLast = true) { sheet = SettingsSheet.Premium }
        }
        SettingsGroup(stringResource(R.string.security)) {
            SettingsToggleRow(
                PhIcon.scanSmiley, stringResource(R.string.fingerprint_or_face), prefs.biometrics,
                subtitle = biometricNote ?: stringResource(R.string.unlock_the_app_and_confirm_payments),
                onChange = { on ->
                    biometricNote = null
                    if (!on) prefs.changeBiometrics(false)
                    else if (!BiometricGate.available(context)) biometricNote = noBiometric
                    else (context as? FragmentActivity)?.let { a -> BiometricGate.authenticate(a, turnOnBiometric) { ok -> if (ok) prefs.changeBiometrics(true) } }
                },
            )
            SettingsRow(PhIcon.lock, stringResource(R.string.change_passcode)) { sheet = SettingsSheet.ChangePasscode }
            SettingsRow(PhIcon.shieldCheck, stringResource(R.string.trusted_devices), stringResource(R.string.this_phone)) { sheet = SettingsSheet.Devices }
            SettingsRow(PhIcon.bellRinging, stringResource(R.string.security_alerts), stringResource(R.string.always_on), showsChevron = false) {}
            SettingsToggleRow(
                PhIcon.warning, stringResource(R.string.freeze_account), prefs.frozen, tint = c.danger, isLast = true,
                subtitle = if (prefs.frozen) stringResource(R.string.sending_and_adding_money_are_paused) else stringResource(R.string.pause_everything_if_you_lose_your_phone),
                onChange = { on -> if (on) sheet = SettingsSheet.ConfirmFreeze else prefs.changeFrozen(false) },
            )
        }
        SettingsGroup(stringResource(R.string.preferences)) {
            SettingsRow(PhIcon.globe, stringResource(R.string.language), prefs.language.nativeName) { sheet = SettingsSheet.Language }
            SettingsRow(if (prefs.appearance == Appearance.Light) PhIcon.sun else PhIcon.moon, stringResource(R.string.appearance), stringResource(prefs.appearance.title)) { sheet = SettingsSheet.Appearance }
            SettingsRow(PhIcon.bellRinging, stringResource(R.string.notifications)) { sheet = SettingsSheet.Notifications }
            SettingsRow(PhIcon.globe, stringResource(R.string.rate_widget)) { sheet = SettingsSheet.RateWidget }
            SettingsToggleRow(PhIcon.eye, stringResource(R.string.hide_balances), prefs.hideBalances, subtitle = stringResource(R.string.show_instead_of_amounts_on_home), isLast = true, onChange = prefs::changeHideBalances)
        }
        SettingsGroup(stringResource(R.string.help_and_safety)) {
            SettingsRow(PhIcon.users, stringResource(R.string.chat_with_support)) { if (live) onComingSoon(R.string.chat_with_support) else sheet = SettingsSheet.Chat }
            SettingsRow(PhIcon.fileText, stringResource(R.string.help_center)) { sheet = SettingsSheet.Help }
            SettingsRow(PhIcon.warningCircle, stringResource(R.string.report_a_problem)) { if (live) onComingSoon(R.string.report_a_problem) else sheet = SettingsSheet.Report }
            SettingsRow(PhIcon.shieldCheck, stringResource(R.string.avoid_scams), isLast = true) { sheet = SettingsSheet.ScamTips }
        }
        SettingsGroup(stringResource(R.string.rewards)) {
            SettingsRow(PhIcon.users, stringResource(R.string.invite_friends)) { sheet = SettingsSheet.Invite }
            SettingsRow(PhIcon.star, stringResource(R.string.rewards), isLast = true) { sheet = SettingsSheet.Rewards }
        }
        SettingsGroup(stringResource(R.string.legal_and_data)) {
            SettingsRow(PhIcon.fileText, stringResource(R.string.terms_of_service)) { sheet = SettingsSheet.ComingSoon(R.string.terms_of_service) }
            SettingsRow(PhIcon.lock, stringResource(R.string.privacy_policy)) { sheet = SettingsSheet.ComingSoon(R.string.privacy_policy) }
            SettingsRow(PhIcon.identificationCard, stringResource(R.string.your_data), isLast = true) { sheet = SettingsSheet.ComingSoon(R.string.your_data) }
        }
        SettingsGroup(stringResource(R.string.about)) {
            Row(Modifier.fillMaxWidth().heightIn(min = 52.dp).padding(horizontal = BSpacing.sm).semantics(mergeDescendants = true) {}, verticalAlignment = Alignment.CenterVertically) {
                Text(stringResource(R.string.version), style = bType(BTypography.body), color = c.textPrimary, modifier = Modifier.weight(1f))
                Text(version, style = bType(BTypography.callout).copy(fontFeatureSettings = "tnum"), color = c.textSecondary)
            }
            Box(Modifier.padding(start = BSpacing.sm).fillMaxWidth().height(1.dp).background(c.separator))
            Row(Modifier.padding(BSpacing.sm).semantics(mergeDescendants = true) {}, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm), verticalAlignment = Alignment.Top) {
                Text(stringResource(R.string.simulated), style = bType(BTypography.caption, FontWeight.SemiBold), color = c.textPrimary, modifier = Modifier.clip(CircleShape).background(c.gold.copy(alpha = 0.3f)).padding(horizontal = BSpacing.xs, vertical = 3.dp))
                Text(stringResource(R.string.this_is_a_demo_build_no_real_money_moves), style = bType(BTypography.caption), color = c.textSecondary)
            }
        }
        Box(
            Modifier.fillMaxWidth().heightIn(min = BSize.button).clip(CircleShape).background(c.surface).pressable({ sheet = SettingsSheet.ConfirmSignOut }),
            contentAlignment = Alignment.Center,
        ) { Text(stringResource(R.string.sign_out), style = bType(BTypography.headline), color = c.danger) }
    }

    val close = { sheet = null }
    when (val s = sheet) {
        null -> Unit
        SettingsSheet.Language -> LanguageSheet(prefs, close)
        SettingsSheet.Appearance -> AppearanceSheet(prefs, close)
        SettingsSheet.Notifications -> NotificationsSheet(prefs, close)
        SettingsSheet.ScamTips -> ScamTipsPage(close)
        SettingsSheet.Devices -> TrustedDevicesPage(devices ?: remember { PreviewTrustedDevicesRepository("${Build.MANUFACTURER} ${Build.MODEL}".trim().replaceFirstChar { it.uppercase() }) }, close)
        SettingsSheet.ChangePasscode -> ChangePasscodeSheet(passcodes, close)
        SettingsSheet.ConfirmFreeze -> BDialog(
            stringResource(R.string.freeze_your_account), stringResource(R.string.sending_and_adding_money_pause_until_you), stringResource(R.string.freeze_account), close, destructive = true,
        ) { prefs.changeFrozen(true); close() }
        SettingsSheet.ConfirmSignOut -> BDialog(stringResource(R.string.sign_out_of_borderless), null, stringResource(R.string.sign_out), close, destructive = true) { close(); onSignOut() }
        SettingsSheet.Chat -> SupportChatDialog(close)
        SettingsSheet.Premium -> PremiumPage(prefs.premium, prefs::changePremium, close)
        SettingsSheet.Help -> com.borderless.android.help.HelpCenterFlow(close)
        SettingsSheet.Invite -> com.borderless.android.rewards.InviteFriendsPage(remember { com.borderless.android.rewards.PreviewGrowthRepository() }, close)
        SettingsSheet.Rewards -> com.borderless.android.rewards.RewardsPage(remember { com.borderless.android.rewards.PreviewGrowthRepository() }, close)
        SettingsSheet.RateWidget -> com.borderless.android.widget.RateWidgetGuide(close)
        SettingsSheet.Report -> com.borderless.android.help.ReportProblemPage(problemTransfers, null, support, close)
        is SettingsSheet.ComingSoon -> BPage(close, title = stringResource(s.title)) {
            Text(stringResource(R.string.coming_soon), style = bType(BTypography.body), color = c.textSecondary)
        }
    }
}

@Composable
private fun OptionRow(title: String, subtitle: String? = null, selected: Boolean, isLast: Boolean, onClick: () -> Unit) {
    val c = BTheme.colors
    Column {
        Row(
            Modifier.fillMaxWidth().heightIn(min = BSize.row).pressable(onClick, Role.RadioButton).padding(horizontal = BSpacing.md),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(Modifier.weight(1f)) {
                Text(title, style = bType(BTypography.body), color = c.textPrimary)
                if (subtitle != null) Text(subtitle, style = bType(BTypography.caption), color = c.textSecondary)
            }
            if (selected) Ph(PhIcon.check, PhWeight.Bold, 16.dp, c.accent, stringResource(R.string.selected))
        }
        if (!isLast) Box(Modifier.padding(start = BSpacing.md).fillMaxWidth().height(1.dp).background(c.separator))
    }
}

@Composable
fun LanguageSheet(prefs: AppPrefs, onDismiss: () -> Unit) {
    val c = BTheme.colors
    BPage(onDismiss, title = stringResource(R.string.language)) {
        Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(c.surface)) {
            AppLanguage.entries.forEachIndexed { i, l ->
                OptionRow(l.nativeName, selected = prefs.language == l, isLast = i == AppLanguage.entries.lastIndex) { prefs.changeLanguage(l); onDismiss() }
            }
        }
        if (prefs.language != AppLanguage.English) Text(
            stringResource(R.string.translations_are_on_their_way_until_then), style = bType(BTypography.caption), color = c.textSecondary,
        )
    }
}

@Composable
private fun AppearanceSheet(prefs: AppPrefs, onDismiss: () -> Unit) {
    val c = BTheme.colors
    BPage(onDismiss, title = stringResource(R.string.appearance)) {
        Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(BRadius.md)).background(c.surface)) {
            Appearance.entries.forEachIndexed { i, a ->
                OptionRow(stringResource(a.title), selected = prefs.appearance == a, isLast = i == Appearance.entries.lastIndex) { prefs.changeAppearance(a); onDismiss() }
            }
        }
    }
}

@Composable
private fun NotificationsSheet(prefs: AppPrefs, onDismiss: () -> Unit) {
    val c = BTheme.colors
    BPage(onDismiss, title = stringResource(R.string.notifications)) {
        SettingsGroup(stringResource(R.string.tell_me_about)) {
            SettingsToggleRow(PhIcon.paperPlaneTilt, stringResource(R.string.transfer_updates), prefs.transferUpdates, subtitle = stringResource(R.string.when_money_is_sent_delayed_or_delivered), onChange = prefs::changeTransferUpdates)
            SettingsToggleRow(PhIcon.bellRinging, stringResource(R.string.rate_alerts), prefs.rateAlerts, subtitle = stringResource(R.string.when_the_rate_reaches_a_level_you_set), onChange = prefs::changeRateAlerts)
            SettingsToggleRow(PhIcon.star, stringResource(R.string.offers_and_holidays), prefs.offers, subtitle = stringResource(R.string.genna_fasika_meskel_and_rewards), isLast = true, onChange = prefs::changeOffers)
        }
        Text(
            stringResource(R.string.security_alerts_are_set_under_security_w),
            style = bType(BTypography.caption), color = c.textSecondary,
        )
    }
}

private data class Tip(val icon: PhIcon, @StringRes val title: Int, @StringRes val body: Int)

private val scamTips = listOf(
    Tip(PhIcon.lock, R.string.we_never_ask_for_your_passcode_or_a_code, R.string.borderless_will_never_message_call_or_em),
    Tip(PhIcon.users, R.string.only_send_to_people_you_know, R.string.if_someone_you_haven_t_met_asks_for_mone),
    Tip(PhIcon.check, R.string.check_the_name_before_you_pay, R.string.we_show_the_name_on_the_account_if_it_is),
    Tip(PhIcon.warningCircle, R.string.use_licensed_channels, R.string.informal_transfers_can_get_a_family_s_ac),
    Tip(PhIcon.clock, R.string.urgent_means_suspicious, R.string.pressure_to_act_right_now_is_a_warning_s),
)

/** Feature #22: the warnings that matter for this corridor. */
@Composable
fun ScamTipsPage(onDismiss: () -> Unit) {
    val c = BTheme.colors
    BPage(onDismiss, title = stringResource(R.string.avoid_scams)) {
        Text(stringResource(R.string.five_things_to_check_before_you_send_mon), style = bType(BTypography.body), color = c.textSecondary)
        SettingsGroup(stringResource(R.string.stay_safe)) {
            scamTips.forEachIndexed { i, tip ->
                Row(Modifier.padding(BSpacing.sm).semantics(mergeDescendants = true) {}, horizontalArrangement = Arrangement.spacedBy(BSpacing.sm), verticalAlignment = Alignment.Top) {
                    Box(Modifier.size(36.dp).clip(CircleShape).background(c.background), contentAlignment = Alignment.Center) { Ph(tip.icon, PhWeight.Regular, 20.dp, c.accent) }
                    Column(verticalArrangement = Arrangement.spacedBy(BSpacing.xxs)) {
                        Text(stringResource(tip.title), style = bType(BTypography.headline), color = c.textPrimary)
                        Text(stringResource(tip.body), style = bType(BTypography.callout), color = c.textSecondary)
                    }
                }
                if (i < scamTips.lastIndex) Box(Modifier.padding(start = 60.dp).fillMaxWidth().height(1.dp).background(c.separator))
            }
        }
    }
}

/** Current passcode, a new one, and again, on our own keypad (iOS `ChangePasscodeSheet`). */
@Composable
private fun ChangePasscodeSheet(repository: PasscodeRepository, onDismiss: () -> Unit) {
    val c = BTheme.colors
    val scope = rememberCoroutineScope()
    val model = remember { ChangePasscodeModel(repository, scope) }
    val s by model.state.collectAsState()
    val title = when (s.step) {
        PasscodeStep.Current -> stringResource(R.string.enter_your_current_passcode)
        PasscodeStep.New -> stringResource(R.string.choose_a_new_passcode)
        PasscodeStep.Confirm -> stringResource(R.string.confirm_your_new_passcode)
    }
    BPage(onDismiss, title = stringResource(R.string.change_passcode)) {
        if (s.done) {
            Column(Modifier.fillMaxWidth().padding(vertical = BSpacing.lg), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(BSpacing.sm)) {
                Ph(PhIcon.checkCircle, PhWeight.Fill, 56.dp, c.success)
                Text(stringResource(R.string.passcode_changed), style = bType(BTypography.title), color = c.textPrimary)
                Text(stringResource(R.string.use_your_new_passcode_next_time_you_log), style = bType(BTypography.body), color = c.textSecondary, textAlign = TextAlign.Center)
            }
            PrimaryButton(stringResource(R.string.done), onClick = onDismiss)
        } else {
            Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(BSpacing.md)) {
                Text(title, style = bType(BTypography.headline), color = c.textPrimary)
                PinDots(s.entry.length, hasError = s.error != null)
                Box(Modifier.heightIn(min = 40.dp), contentAlignment = Alignment.TopCenter) {
                    if (s.error != null) Text(s.error!!.resolve(), style = bType(BTypography.callout), color = c.danger, textAlign = TextAlign.Center)
                }
                if (!s.locked) NumberPad(onDigit = model::digit, onDelete = model::delete)
            }
        }
    }
}

@Composable
fun SupportChatDialog(onDismiss: () -> Unit) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val model = remember { com.borderless.android.support.ChatViewModel(com.borderless.android.support.StubChatClient(), com.borderless.android.support.PrefsChatStore(context), scope) }
    androidx.compose.ui.window.Dialog(
        onDismissRequest = onDismiss,
        properties = androidx.compose.ui.window.DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false),
    ) { com.borderless.android.support.ChatScreen(model, onDismiss) }
}
