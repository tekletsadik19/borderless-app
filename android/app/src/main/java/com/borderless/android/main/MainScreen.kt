package com.borderless.android.main

import kotlinx.coroutines.launch
import com.borderless.android.R
import com.borderless.android.home.HomeService
import com.borderless.android.recurring.PreviewRecurringRepository
import com.borderless.android.recurring.RecurringFlow
import com.borderless.android.rates.PreviewRateAlertsRepository
import com.borderless.android.rates.RateAlertsFlow
import com.borderless.android.activity.ActivityFlow
import com.borderless.android.activity.TransferReceipt
import com.borderless.android.activity.dayLabel
import com.borderless.android.bills.BillPayFlow
import com.borderless.android.bills.PreviewBillPayRepository
import com.borderless.android.card.CardFlow
import com.borderless.android.card.PreviewCardRepository
import com.borderless.android.pot.FamilyPotFlow
import com.borderless.android.savings.PreviewSavingsRepository
import com.borderless.android.savings.SavingsFlow
import com.borderless.android.split.PreviewSplitRepository
import com.borderless.android.split.SplitFlow
import com.borderless.android.pot.PreviewFamilyPotRepository
import com.borderless.android.help.ProblemTransfer
import com.borderless.android.profile.PreviewKycRepository
import com.borderless.android.profile.ProfilePage
import com.borderless.android.profile.VerifyFlow
import com.borderless.android.profile.VerifyModel
import com.borderless.android.home.Balance
import com.borderless.android.design.BFlow
import com.borderless.android.wallet.*
import androidx.annotation.StringRes
import androidx.compose.ui.res.stringResource
import androidx.compose.animation.Crossfade
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.borderless.android.design.BSpacing
import com.borderless.android.design.BTheme
import com.borderless.android.design.BTypography
import com.borderless.android.design.Ph
import com.borderless.android.design.PhIcon
import com.borderless.android.design.PhWeight
import com.borderless.android.design.bType
import com.borderless.android.design.pressable
import com.borderless.android.home.HomeData
import com.borderless.android.home.HomeRepository
import com.borderless.android.home.HomeAction
import com.borderless.android.home.HomeScreen
import com.borderless.android.design.AppPrefs
import com.borderless.android.design.BPage
import com.borderless.android.design.PrimaryButton
import com.borderless.android.home.RecipientItem
import com.borderless.android.home.TransferTone
import com.borderless.android.recipients.PreviewRecipientsRepository
import com.borderless.android.recipients.RecipientTransfer
import com.borderless.android.recipients.RecipientsScreen
import com.borderless.android.recipients.RecipientsStore
import com.borderless.android.send.SendAction
import com.borderless.android.settings.PasscodeRepository
import com.borderless.android.settings.SettingsProfile
import com.borderless.android.settings.SettingsScreen
import com.borderless.android.settings.VerificationStatus
import androidx.compose.runtime.collectAsState
import com.borderless.android.send.PreviewSendRepository
import com.borderless.android.send.SendFlow
import com.borderless.android.send.SendMvi
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope

private enum class Tab(@StringRes val title: Int, val icon: PhIcon) {
    Home(R.string.home, PhIcon.house), Send(R.string.send, PhIcon.paperPlaneTilt),
    Recipients(R.string.recipients, PhIcon.addressBook), Settings(R.string.settings, PhIcon.gear),
}

/** The signed-in shell: four tabs, filled glyph + accent for the selected one, hairline on top. */
@Composable
fun MainScreen(
    repository: HomeRepository,
    prefs: AppPrefs,
    profilePhone: String?,
    passcodes: PasscodeRepository,
    onSignOut: () -> Unit,
    /** Where saved recipients live: the real service when signed in for real, the preview fixtures otherwise. */
    recipients: com.borderless.android.recipients.RecipientsRepository? = null,
    /** The ledger: the real service when signed in for real, a lived-in preview otherwise. */
    walletRepository: WalletRepository? = null,
    /** Quotes and transfers: the real services when signed in for real, the preview fixtures otherwise. */
    sendRepository: com.borderless.android.send.SendRepository? = null,
    /** Identity checks: the real KYC service when signed in for real. */
    kycRepository: com.borderless.android.profile.KycRepository? = null,
    /** Savings: the real service when signed in for real. */
    savingsRepository: com.borderless.android.savings.SavingsRepository? = null,
    /** Bill pay, recurring sends, rate alerts and referrals: the real services when signed in for real. */
    billPayRepository: com.borderless.android.bills.BillPayRepository? = null,
    recurringRepository: com.borderless.android.recurring.RecurringRepository? = null,
    rateAlertsRepository: com.borderless.android.rates.RateAlertsRepository? = null,
    growthRepository: com.borderless.android.rewards.GrowthRepository? = null,
    /** The signed-in account's devices. */
    devicesRepository: com.borderless.android.settings.TrustedDevicesRepository? = null,
    /**
     * Signed in for real. Card, family pot, split, premium, support chat and Chat Pay have no service behind them yet,
     * so they say "coming soon" rather than show made-up balances, people and replies.
     */
    live: Boolean = false,
    /** A launcher shortcut or the rate widget asked for somewhere (consumed once). */
    shortcut: com.borderless.android.shortcuts.ShortcutTarget? = null,
    onShortcutHandled: () -> Unit = {},
) {
    var tab by rememberSaveable { mutableStateOf(Tab.Home) }
    // Home reloads when a send ends (a new transfer, a new balance); what is on screen stays until the answer arrives.
    var homeReload by remember { mutableStateOf(0) }
    var loaded by remember { mutableStateOf<HomeData?>(null) }
    LaunchedEffect(repository, homeReload) { loaded = repository.load() }
    // The wallet is the source of truth for balances, so a top-up or conversion shows on Home straight away.
    val wallet = remember { walletRepository ?: PreviewWalletRepository() }
    LaunchedEffect(wallet) { (wallet as? ConnectWalletClient)?.refresh() }
    val walletBalances by wallet.balances.collectAsState()
    val data = loaded?.copy(
        totalEuro = walletBalances.totalInEuro(),
        balances = Currency.entries.mapNotNull { cur -> walletBalances[cur]?.let { Balance(cur.money(it), cur.region) } },
    )
    var addMoneyFor by rememberSaveable { mutableStateOf<String?>(null) }
    var convertFrom by rememberSaveable { mutableStateOf<String?>(null) }
    var addingCurrency by rememberSaveable { mutableStateOf(false) }
    val c = BTheme.colors
    // A fresh flow per visit: bumped when a send finishes or is abandoned from Home.
    var sendKey by rememberSaveable { mutableStateOf(0) }
    var preferredId by rememberSaveable { mutableStateOf<String?>(null) }
    var showAddRecipient by rememberSaveable { mutableStateOf(false) }
    var profileOpen by rememberSaveable { mutableStateOf(false) }
    var verifying by rememberSaveable { mutableStateOf(false) }
    var nameFirst by rememberSaveable { mutableStateOf<String?>(null) }
    var nameLast by rememberSaveable { mutableStateOf<String?>(null) }
    var statusName by rememberSaveable { mutableStateOf<String?>(null) }
    val kyc = remember { kycRepository ?: PreviewKycRepository() }
    var service by rememberSaveable { mutableStateOf<String?>(null) }
    val recurring = remember { recurringRepository ?: PreviewRecurringRepository() }
    val rateAlerts = remember { rateAlertsRepository ?: PreviewRateAlertsRepository() }
    val pot = remember { PreviewFamilyPotRepository() }
    val savingsRepo = remember { savingsRepository ?: PreviewSavingsRepository.demo() }
    var savingsStart by rememberSaveable { mutableStateOf<Int?>(null) }
    var savingsOverview by remember { mutableStateOf<com.borderless.android.savings.SavingsOverview?>(null) }
    // Home hears Savings once, and again whenever a service page closes (a move changes the balance).
    LaunchedEffect(service) { if (service == null) savingsOverview = runCatching { savingsRepo.overview() }.getOrNull() }
    val billRepo = remember { billPayRepository ?: PreviewBillPayRepository() }
    val splitRepo = remember { PreviewSplitRepository() }
    val cardRepo = remember { PreviewCardRepository(wallet) }
    var activityOpen by rememberSaveable { mutableStateOf(false) }
    val context = androidx.compose.ui.platform.LocalContext.current
    var receiptId by rememberSaveable { mutableStateOf<String?>(null) }
    var reportId by rememberSaveable { mutableStateOf<String?>(null) }
    val support = remember { com.borderless.android.help.PreviewSupportRepository() }
    var chatOpen by rememberSaveable { mutableStateOf(false) }
    // Chat Pay: "" opens the list, "r:<id>" a recipient's thread, "t:<id>" a thread by id.
    var chatPayStart by rememberSaveable { mutableStateOf<String?>(null) }
    var comingSoon by rememberSaveable { mutableStateOf<Int?>(null) }
    var recurringPrefillName by rememberSaveable { mutableStateOf<String?>(null) }
    var recurringPrefillEuros by rememberSaveable { mutableStateOf(0L) }
    var inviteOpen by rememberSaveable { mutableStateOf(false) }
    val growth = remember { growthRepository ?: com.borderless.android.rewards.PreviewGrowthRepository() }
    var widgetGuide by rememberSaveable { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val store = remember { RecipientsStore(recipients ?: PreviewRecipientsRepository(), scope).also { it.load() } }
    val sendRepo = remember { sendRepository ?: PreviewSendRepository(store.repository) }
    val chatPay = remember { com.borderless.android.chatpay.PreviewChatPayRepository(store.repository) }
    var pendingRequest by remember { mutableStateOf<com.borderless.android.chatpay.PendingMoneyRequest?>(null) }
    // Home hears a money request once, and again whenever Chat Pay closes (an answer clears it).
    LaunchedEffect(chatPayStart) { if (chatPayStart == null && !live) pendingRequest = runCatching { chatPay.pendingRequests().firstOrNull() }.getOrNull() }
    val saved by store.state.collectAsState()
    val locked = rememberAppLock(prefs)

    val shownFirst = nameFirst ?: data?.firstName
    val shownLast = nameLast ?: data?.lastName?.takeIf { it.isNotBlank() }
    val shownStatus = statusName?.let { VerificationStatus.valueOf(it) } ?: data?.verification ?: VerificationStatus.Verified

    fun openSend(id: String?) { preferredId = id; sendKey++; tab = Tab.Send }

    // Waits for Home to load; a frozen (locked) app drops the request rather than skipping the lock.
    LaunchedEffect(shortcut, loaded != null, saved.loaded) {
        val target = shortcut ?: return@LaunchedEffect
        if (prefs.frozen) { onShortcutHandled(); return@LaunchedEffect }
        if (loaded == null) return@LaunchedEffect
        when (target) {
            com.borderless.android.shortcuts.ShortcutTarget.Send -> openSend(null)
            com.borderless.android.shortcuts.ShortcutTarget.AddMoney -> addMoneyFor = (walletBalances.keys.firstOrNull() ?: Currency.EUR).code
            is com.borderless.android.shortcuts.ShortcutTarget.SendTo -> { if (!saved.loaded) return@LaunchedEffect; openSend(target.recipientId) }
        }
        onShortcutHandled()
    }
    // The long-press menu on the app icon lists the people saved most recently.
    val appContext = androidx.compose.ui.platform.LocalContext.current.applicationContext
    LaunchedEffect(saved.recipients, saved.loaded) { if (saved.loaded) com.borderless.android.shortcuts.AppShortcuts.publish(appContext, saved.recipients) }
    // Once Home has settled, suggest the rate widget if it isn't on the Home Screen yet.
    LaunchedEffect(tab, loaded != null) {
        if (tab != Tab.Home || loaded == null) return@LaunchedEffect
        kotlinx.coroutines.delay(2000)
        if (service == null && chatPayStart == null && !profileOpen &&
            com.borderless.android.widget.WidgetPromptPolicy.shouldPrompt(com.borderless.android.widget.RateWidget.isInstalled(context), prefs.widgetPromptShownAt, System.currentTimeMillis())) {
            prefs.markWidgetPromptShown(); widgetGuide = true
        }
    }
    Box(Modifier.fillMaxSize()) {
    Column(Modifier.fillMaxSize().background(c.background)) {
        Box(Modifier.weight(1f).fillMaxWidth()) {
            Crossfade(tab, animationSpec = tween(160), label = "tab") { t ->
                when (t) {
                    Tab.Home -> data?.let { d ->
                        val shown = if (saved.loaded && !saved.loadFailed) d.copy(recipients = saved.recipients.map { RecipientItem(it.id, it.displayName) }) else d
                        HomeScreen(
                            shown, prefs.hideBalances, { prefs.changeHideBalances(!prefs.hideBalances) },
                            pendingRequest = pendingRequest, frozen = prefs.frozen, savings = savingsOverview, savingsInvitationDismissed = prefs.savingsPromoDismissed, onDismissSavingsInvitation = prefs::dismissSavingsPromo,
                        ) { action ->
                            when (action) {
                                HomeAction.Send -> openSend(null)
                                is HomeAction.Recipient -> openSend(action.id)
                                HomeAction.AddRecipient -> { showAddRecipient = true; tab = Tab.Recipients }
                                is HomeAction.AddMoney -> addMoneyFor = action.currency
                                is HomeAction.Convert -> convertFrom = action.currency
                                HomeAction.AddCurrency -> addingCurrency = true
                                HomeAction.Help -> if (live) comingSoon = R.string.chat_with_support else chatOpen = true
                                HomeAction.Notifications -> comingSoon = R.string.notifications
                                HomeAction.Verify -> profileOpen = true
                                HomeAction.AllActivity -> activityOpen = true
                                is HomeAction.OpenTransfer -> receiptId = action.id
                                is HomeAction.OpenThread -> if (live) comingSoon = R.string.messages else chatPayStart = "r:${action.recipientId}"
                                HomeAction.Invite -> inviteOpen = true
                                HomeAction.SavingsAdd -> { savingsStart = 0; service = HomeService.Savings.name }
                                is HomeAction.Service -> when (action.service) {
                                    HomeService.FamilyPot, HomeService.Card, HomeService.Split -> if (live) comingSoon = action.service.title else service = action.service.name
                                    HomeService.Recurring, HomeService.RateAlerts, HomeService.Bills, HomeService.Savings -> service = action.service.name
                                    else -> comingSoon = action.service.title
                                }
                            }
                        }
                    } ?: Box(Modifier.fillMaxSize())
                    Tab.Send -> {
                        val d = data
                        if (prefs.frozen) FrozenNotice { tab = Tab.Settings }
                        else if (d == null) Box(Modifier.fillMaxSize()) else androidx.compose.runtime.key(sendKey) {
                            val mvi = remember {
                                SendMvi(
                                    sendRepo, scope,
                                    balanceMinor = walletBalances[Currency.EUR] ?: 0,
                                    balances = walletBalances.mapKeys { it.key.code },
                                    sentBefore = d.transfers.map { it.recipientName }.toSet(),
                                    onCreated = { t, r -> (wallet as? ConnectWalletClient)?.refresh(); homeReload++; chatPay.postTransferCard(t.id, r.id) },
                                )
                            }
                            // Tapped on Home or Recipients: skip the list and lock the rate for them.
                            LaunchedEffect(preferredId) {
                                preferredId?.let { id -> sendRepo.recipients().firstOrNull { it.id == id }?.let { mvi.send(SendAction.Prefer(it)) } }
                            }
                            SendFlow(mvi) { sendKey++; homeReload++; (wallet as? ConnectWalletClient)?.let { w -> scope.launch { w.refresh() } }; tab = Tab.Home }
                        }
                    }
                    Tab.Recipients -> RecipientsScreen(
                        store,
                        transfers = data?.transfers.orEmpty().map { RecipientTransfer(it.recipientName, it.send, dayLabel(it.createdAt), it.tone == TransferTone.Done) },
                        showAdd = showAddRecipient, onShowAdd = { showAddRecipient = it },
                        onSend = { openSend(it.id) },
                        onMessages = { if (live) comingSoon = R.string.messages else chatPayStart = "" },
                    )
                    Tab.Settings -> SettingsScreen(
                        prefs, SettingsProfile(listOfNotNull(shownFirst, shownLast).joinToString(" ").ifBlank { stringResource(R.string.your_account) }, profilePhone, shownStatus), passcodes, onSignOut,
                        onOpenProfile = { profileOpen = true },
                        devices = devicesRepository, live = live, onComingSoon = { comingSoon = it },
                        problemTransfers = data?.transfers.orEmpty().map { ProblemTransfer(it.id, "${it.recipientName}, ${it.send.formatted()}") },
                    )
                }
            }
        }
        // Sending is a full-screen flow with its own close and back, as on iOS; the bar returns when the account is frozen.
        if (tab != Tab.Send || prefs.frozen) {
            Box(Modifier.fillMaxWidth().height(1.dp).background(c.separator))
            Row(Modifier.fillMaxWidth().background(c.background).navigationBarsPadding().height(64.dp)) {
                Tab.entries.forEach { t -> TabItem(t, t == tab, Modifier.weight(1f)) { tab = t } }
            }
        }
    }
    addMoneyFor?.let { code ->
        val cur = Currency.of(code) ?: Currency.EUR
        BFlow({ addMoneyFor = null }) { close -> AddMoneyFlow(remember { AddMoneyModel(wallet, scope, cur) }, close) }
    }
    convertFrom?.let { code ->
        // Convert from something you hold: fall back to the first balance with money in it.
        val cur = Currency.of(code)?.takeIf { (walletBalances[it] ?: 0) > 0 } ?: walletBalances.entries.firstOrNull { it.value > 0 }?.key ?: Currency.EUR
        BFlow({ convertFrom = null }) { close -> ConvertFlow(remember { ConvertModel(wallet, scope, cur) }, close) }
    }
    if (addingCurrency) BPage({ addingCurrency = false }, title = stringResource(R.string.add_a_currency)) {
        AddCurrencyList(walletBalances.keys) { cur -> addingCurrency = false; addMoneyFor = cur.code }
    }
    if (profileOpen) ProfilePage(
        shownFirst.orEmpty(), shownLast.orEmpty(), shownStatus,
        onSaveName = { f, l -> nameFirst = f; nameLast = l },
        onVerify = { verifying = true }, onDismiss = { profileOpen = false },
    )
    if (verifying) BFlow({ verifying = false }) { close ->
        VerifyFlow(remember { VerifyModel(kyc, scope) }, close) { status -> status?.let { statusName = it.name } }
    }
    if (activityOpen && data != null) ActivityFlow(data.transfers, wallet, onOpen = { receiptId = it.id }, onDismiss = { activityOpen = false })
    chatPayStart?.let { start ->
        com.borderless.android.chatpay.ChatPayFlow(
            chatPay, saved.recipients, data?.transfers.orEmpty(), billRepo,
            start = when { start.startsWith("r:") -> com.borderless.android.chatpay.ChatPayOrigin.Recipient(start.drop(2)); start.startsWith("t:") -> com.borderless.android.chatpay.ChatPayOrigin.Thread(start.drop(2)); else -> null },
            onSendTo = { chatPayStart = null; openSend(it.id) },
            onOpenTransfer = { receiptId = it.id },
            onDismiss = { chatPayStart = null },
        )
    }
    data?.transfers?.firstOrNull { it.id == receiptId }?.let { t ->
        TransferReceipt(
            t,
            onSendAgain = { activityOpen = false; openSend(saved.recipients.firstOrNull { it.displayName == t.recipientName }?.id) },
            onTalk = { if (live) comingSoon = R.string.chat_with_support else chatOpen = true },
            onReport = { if (live) comingSoon = R.string.report_a_problem else reportId = t.id },
            onRepeat = { activityOpen = false; recurringPrefillName = t.recipientName; recurringPrefillEuros = t.send.minorUnits / 100; service = HomeService.Recurring.name },
            onDismiss = { receiptId = null },
        )
    }
    reportId?.let { id ->
        com.borderless.android.help.ReportProblemPage(
            data?.transfers.orEmpty().map { ProblemTransfer(it.id, "${it.recipientName}, ${it.send.formatted()}") }, id, support, onDismiss = { reportId = null },
        )
    }
    when (service?.let { HomeService.valueOf(it) }) {
        HomeService.Recurring -> RecurringFlow(recurring, saved.recipients, recurringPrefillName?.let { com.borderless.android.recurring.RecurringPrefill(it, recurringPrefillEuros) }) { service = null; recurringPrefillName = null }
        HomeService.RateAlerts -> RateAlertsFlow(rateAlerts) { service = null }
        HomeService.FamilyPot -> FamilyPotFlow(pot, wallet) { service = null }
        HomeService.Savings -> SavingsFlow(savingsRepo, wallet, prefs.frozen, prefs.biometrics, startAdding = savingsStart) { service = null; savingsStart = null }
        HomeService.Bills -> BillPayFlow(billRepo, wallet, prefs.frozen) { service = null }
        HomeService.Split -> SplitFlow(splitRepo, wallet, saved.recipients, prefs.frozen) { service = null }
        HomeService.Card -> CardFlow(cardRepo, wallet) { service = null }
        else -> Unit
    }
    if (inviteOpen) com.borderless.android.rewards.InviteFriendsPage(growth, { inviteOpen = false })
    if (widgetGuide) com.borderless.android.widget.RateWidgetGuide { widgetGuide = false }
    if (chatOpen) com.borderless.android.settings.SupportChatDialog { chatOpen = false }
    comingSoon?.let { title -> BPage({ comingSoon = null }, title = stringResource(title)) {
        Text(stringResource(R.string.coming_soon), style = bType(BTypography.body), color = c.textSecondary)
    } }
    if (locked.value) LockedScreen(locked)
    }
}

/** Sending is paused while the account is frozen (Settings > Freeze account). */
@Composable
private fun FrozenNotice(onOpenSettings: () -> Unit) {
    val c = BTheme.colors
    Column(
        Modifier.fillMaxSize().statusBarsPadding().padding(horizontal = BSpacing.xl),
        horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center,
    ) {
        Box(Modifier.size(72.dp).clip(CircleShape).background(c.danger.copy(alpha = 0.12f)), contentAlignment = Alignment.Center) {
            Ph(PhIcon.warning, PhWeight.Regular, 32.dp, c.danger)
        }
        Text(stringResource(R.string.your_account_is_frozen), style = bType(BTypography.title), color = c.textPrimary, modifier = Modifier.padding(top = BSpacing.md))
        Text(stringResource(R.string.sending_and_adding_money_are_paused_unfr), style = bType(BTypography.body), color = c.textSecondary, textAlign = TextAlign.Center, modifier = Modifier.padding(top = BSpacing.xs, bottom = BSpacing.md))
        PrimaryButton(stringResource(R.string.open_settings), onClick = onOpenSettings)
    }
}

@Composable
private fun TabItem(tab: Tab, selected: Boolean, modifier: Modifier, onClick: () -> Unit) {
    val c = BTheme.colors
    val tint = if (selected) c.accent else c.textSecondary
    Column(
        modifier.fillMaxSize().pressable(onClick, Role.Tab).semantics { this.selected = selected },
        horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center,
    ) {
        Ph(tab.icon, if (selected) PhWeight.Fill else PhWeight.Regular, 24.dp, tint)
        Text(stringResource(tab.title), style = bType(BTypography.caption, FontWeight.SemiBold).copy(fontSize = androidx.compose.ui.unit.TextUnit(11f, androidx.compose.ui.unit.TextUnitType.Sp)), color = tint, modifier = Modifier.padding(top = 3.dp))
    }
}
