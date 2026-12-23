import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// The signed-in app shell. A native TabView so the bar automatically
/// gets the current OS chrome (including the floating glass bar on iOS 26).
struct MainTabView: View {
    let model: AppModel

    init(model: AppModel) {
        self.model = model
        _recurring = State(initialValue: RecurringViewModel(client: model.send.recurringClient))
    }
    @State private var selection: Tab = {
        let args = ProcessInfo.processInfo.arguments
        if args.contains("-DEBUG_TAB_SETTINGS") { return .settings }
        if args.contains("-DEBUG_TAB_RECIPIENTS") { return .recipients }
        return .home
    }()
    @State private var showsSend = ProcessInfo.processInfo.arguments.contains("-DEBUG_OPEN_SEND")
    private let flags = FeatureFlags()
    @State private var sheet: HomeSheet?
    /// Its own full-screen presentation, not a sheet: a conversation reads as a place, not a card (#36).
    @State private var chatDestination: ChatDestination?

    /// Either a saved recipient's 1:1 thread, or a family group's own thread (#39).
    enum ChatDestination: Identifiable {
        case recipient(Recipient)
        case group(id: String, title: String)

        var id: String {
            switch self {
            case .recipient(let r): "recipient-\(r.id)"
            case .group(let id, _): id
            }
        }
    }
    /// Kept for the session so schedules survive closing the sheet.
    @State private var recurring: RecurringViewModel
    /// The one true freeze flag, owned by `AppModel` (see its doc comment).
    private var frozen: Bool { model.frozen }
    @State private var walletFlow: WalletFlow?
    @State private var showsAddRecipient = false
    @State private var showsWidgetPrompt = false

    /// Full-screen money flows that start from the wallet card.
    enum WalletFlow: Identifiable {
        case addMoney(AddMoneyViewModel)
        case convert(ConvertViewModel)

        var id: String {
            switch self {
            case .addMoney: "add"
            case .convert: "convert"
            }
        }
    }

    /// What Home can put over the tabs. `comingSoon` is a destination that is
    /// not built yet.
    enum HomeSheet: Identifiable {
        case comingSoon(LocalizedStringKey)
        case invite
        case activity
        case receipt(Transfer)
        case frozen
        case report(Transfer)
        case chat(Transfer?)
        case recurring(Transfer?)
        case split
        case familyPot
        case bills
        case rateAlerts
        case profile
        case pickCurrency
        case card
        case savings
        case savingsAdd(Int?)

        /// The "more ways to send" destinations are whole pages, shown full screen. Everything else is a sheet.
        var isPage: Bool {
            switch self {
            case .recurring, .split, .familyPot, .bills, .rateAlerts, .card, .savings, .savingsAdd: true
            default: false
            }
        }

        var id: String {
            switch self {
            case .comingSoon: "soon"
            case .invite: "invite"
            case .activity: "activity"
            case .frozen: "frozen"
            case .report: "report"
            case .chat: "chat"
            case .recurring: "recurring"
            case .split: "split"
            case .familyPot: "pot"
            case .bills: "bills"
            case .rateAlerts: "rateAlerts"
            case .profile: "profile"
            case .pickCurrency: "pickCurrency"
            case .card: "card"
            case .savings: "savings"
            case .savingsAdd: "savingsAdd"
            case .receipt(let transfer): transfer.id
            }
        }
    }

    enum Tab: Hashable { case home, send, recipients, settings }

    /// Regular when idle, fill when selected: the same convention as the
    /// system tab bar, from one icon family that also ships on Android.
    private func tabLabel(_ title: LocalizedStringKey, _ icon: PhIcon, selected: Bool) -> some View {
        Label { Text(title) } icon: { Image(phTab: icon, selected ? .fill : .regular) }
    }

    /// Opens Send, pre-typing the amount picked on Home. Re-checks the
    /// freeze live rather than trusting the cached flag (#bugfix: a stale
    /// copy could block Send after the account was already unfrozen).
    private func openSend(_ amountText: String?, to recipient: Recipient? = nil, from currency: Currency = .eur) async {
        guard await !model.refreshFrozen() else { sheet = .frozen; return }
        model.send.reset()
        model.send.send(.sourceSelected(currency))
        model.send.send(.preferRecipient(recipient))
        for character in amountText ?? "" {
            if character == "." { model.send.send(.amountDecimal) }
            else if let digit = character.wholeNumberValue { model.send.send(.amountDigit(digit)) }
        }
        showsSend = true
    }

    /// For an amount Siri already gave: once the quote is in, go on to Review
    /// (the recipient is chosen, so that step is skipped). If the amount can't
    /// continue (too small, can't fund), it stays on the amount screen, where
    /// the reason is shown.
    private func continueToReview() async {
        for _ in 0..<50 where showsSend {
            let state = model.send.state
            if state.canContinueFromAmount { model.send.send(.continueFromAmount); return }
            if state.failure != nil { return }
            try? await Task.sleep(for: .milliseconds(100))
        }
    }

    private func savingsModel() -> SavingsViewModel {
        SavingsViewModel(
            client: model.send.savingsClient, wallet: model.send.walletClient,
            balances: { [send = model.send] in send.state.balances },
            reload: { [send = model.send] in await send.loadBalances() },
            confirm: { [model] reason in await model.confirmMoneyMove(reason: reason) }
        )
    }

    /// Routes what Home asks for. Only Send and Recipients exist so far; the
    /// rest say so honestly instead of dead-ending.
    private func handle(_ action: HomeAction) async {
        // A frozen account can't move money; everything else still works.
        // Checked live, not from the cached flag (see openSend).
        switch action {
        case .send, .addMoney, .convert:
            if await model.refreshFrozen() { sheet = .frozen; return }
        default: break
        }
        switch action {
        case .send(let amountText, let recipient, let currency): await openSend(amountText, to: recipient, from: currency)
        case .addMoney(let currency):
            walletFlow = .addMoney(AddMoneyViewModel(
                client: model.send.walletClient, currency: currency,
                balances: { [send = model.send] in send.state.balances }, reload: { [send = model.send] in await send.loadBalances() }
            ))
        case .convert(let currency):
            walletFlow = .convert(ConvertViewModel(
                client: model.send.walletClient, from: currency,
                balances: { [send = model.send] in send.state.balances }, reload: { [send = model.send] in await send.loadBalances() }
            ))
        case .addCurrency: sheet = .pickCurrency
        case .addRecipient:
            selection = .recipients
            showsAddRecipient = true
        case .verify, .profile: sheet = .profile
        case .invite: sheet = flags.referral ? .invite : .comingSoon("Invite friends")
        case .notifications: sheet = .comingSoon("Notifications")
        case .help: sheet = .chat(nil)
        case .allActivity: sheet = .activity
        case .openTransfer(let transfer): sheet = .receipt(transfer)
        case .openThread(let recipient): chatDestination = .recipient(recipient)
        case .service(.recurring): sheet = .recurring(nil)
        case .service(.familyPot): sheet = .familyPot
        case .service(.rateAlerts): sheet = .rateAlerts
        case .service(.bills): sheet = frozen ? .frozen : .bills
        case .service(.split): sheet = frozen ? .frozen : .split
        case .service(.card): sheet = .card
        case .service(.savings): sheet = frozen ? .frozen : .savings
        case .savingsAdd(let euros): sheet = frozen ? .frozen : .savingsAdd(euros)
        case .service(let service): sheet = .comingSoon(service.title)
        }
    }

    /// Repeats a past transfer: same person, same amount.
    private func sendAgain(_ transfer: Transfer) async {
        let recipient = model.send.state.recipients.first { $0.displayName == transfer.recipientName }
        sheet = nil
        await openSend(String(transfer.send.minorUnits / 100), to: recipient, from: transfer.send.asCurrency ?? .eur)
    }

    var body: some View {
        TabView(selection: $selection) {
            HomeView(send: model.send, verification: model.session?.verification ?? .notStarted, flags: flags, frozen: frozen, firstName: model.session?.firstName, lastName: model.session?.lastName) { action in Task { await handle(action) } }
                .tabItem { tabLabel("Home", .house, selected: selection == .home) }
                .tag(Tab.home)
            Color.clear
                .tabItem { tabLabel("Send", .paperPlaneTilt, selected: selection == .send) }
                .tag(Tab.send)
            RecipientsTabView(send: model.send, showsAdd: $showsAddRecipient) { recipient in Task { await openSend(nil, to: recipient) } } onMessage: { recipient in chatDestination = .recipient(recipient) } onOpenGroup: { id, title in chatDestination = .group(id: id, title: title) }
                .tabItem { tabLabel("Recipients", .addressBook, selected: selection == .recipients) }
                .tag(Tab.recipients)
            SettingsView(model: model, flags: flags)
                .tabItem { tabLabel("Settings", .gear, selected: selection == .settings) }
                .tag(Tab.settings)
        }
        .tint(BColor.accent)
        .widgetDialog(isPresented: $showsWidgetPrompt)
        // Send is a task, not a place: it opens over the tabs like Revolut's
        // send sheet and returns to wherever the user was.
        .onChange(of: selection) { previous, current in
            guard current == .send else { return }
            selection = previous == .send ? .home : previous
            showsSend = true
        }
        // The freeze lives on the server; AppModel syncs it once at launch
        // (see AppModel.start()) and keeps it current through setFrozen.
        // A tapped notification: open what it is about (#25). `.task(id:)` also
        // catches a tap that arrived before this screen appeared.
        .task(id: model.pendingRoute) {
            guard let route = model.pendingRoute else { return }
            await model.send.loadHistoryIfNeeded()
            switch route {
            case .transfer(let id):
                if let transfer = model.send.transfers.first(where: { $0.id == id }) { showsSend = false; sheet = .receipt(transfer) }
            case .security: selection = .settings
            case .rates: selection = .home
            }
            model.pendingRoute = nil
        }
        // A Home Screen long-press quick action (#8): skips opening the app
        // to a blank Home first.
        .task(id: model.pendingQuickAction) {
            guard let action = model.pendingQuickAction else { return }
            switch action {
            case .send: await openSend(nil)
            case .addMoney: await handle(.addMoney(.eur))
            }
            model.pendingQuickAction = nil
        }
        // Once Home has settled, suggest the rate widget if it isn't installed yet.
        .task {
            try? await Task.sleep(for: .seconds(2))
            guard sheet == nil, !showsSend, selection == .home, await WidgetPromptPolicy.evaluate() else { return }
            WidgetPromptPolicy.markShown()
            withTransaction(Transaction(animation: nil)) { showsWidgetPrompt = true }
        }
        // Siri, Spotlight or Shortcuts (#siri): opens the front of a flow, never
        // finishes one. Send re-checks the freeze like every other entry to it.
        .task(id: model.pendingSiriRequest) {
            guard let request = model.pendingSiriRequest else { return }
            switch request {
            case .send(let recipientID, let amount):
                await model.send.loadRecipientsIfNeeded()
                await openSend(amount?.text, to: model.send.state.recipients.first { $0.id == recipientID }, from: amount?.currency ?? .eur)
                if amount != nil { await continueToReview() }
            case .addMoney: await handle(.addMoney(.eur))
            case .rateAlerts: sheet = .rateAlerts
            }
            model.pendingSiriRequest = nil
        }
        .sheet(item: Binding(get: { sheet.flatMap { $0.isPage ? nil : $0 } }, set: { if $0 == nil, sheet?.isPage == false { sheet = nil } })) { sheet in
            switch sheet {
            case .comingSoon(let title):
                ComingSoonView(title: title).presentationDetents([.medium])
            case .profile:
                ProfileEditView(model: model)
            case .pickCurrency:
                AddCurrencySheet(held: Set(model.send.state.balances.map(\.currency))) { currency in
                    Task { await handle(.addMoney(currency)) }
                }
            case .invite:
                InviteFriendsView(model: RewardsViewModel(client: model.send.growthClient))
            case .frozen:
                FrozenNoticeView().presentationDetents([.medium])
            case .activity:
                ActivityView(transfers: model.send.transfers, walletEntries: model.send.walletEntries) { transfer in self.sheet = .receipt(transfer) }
            case .chat(let transfer):
                ChatView(model: ChatViewModel(transferID: transfer?.id, transferSummary: transfer.map(ChatViewModel.summary(of:))))
            case .report(let transfer):
                ReportProblemView(transfers: model.send.transfers, prefill: transfer)
            case .card, .bills, .rateAlerts, .familyPot, .split, .recurring, .savings, .savingsAdd:
                EmptyView()
            case .receipt(let transfer):
                // Look the transfer up live so a review that changes while the sheet is open shows at once.
                let live = model.send.transfers.first { $0.id == transfer.id } ?? transfer
                TransferDetailView(
                    transfer: live, onSendAgain: { Task { await sendAgain(live) } }, onHelp: { self.sheet = .report(live) }, onTalk: { self.sheet = .chat(live) }, onRepeat: { self.sheet = nil; Task { try? await Task.sleep(for: .milliseconds(450)); self.sheet = .recurring(live) } },
                    onAnswer: { response in await model.send.submitReview(live, response) }
                )
                    .presentationDetents([.large])
            }
        }
        .fullScreenCover(item: Binding(get: { sheet.flatMap { $0.isPage ? $0 : nil } }, set: { if $0 == nil, sheet?.isPage == true { sheet = nil } })) { page in
            switch page {
            case .card:
                CardView(model: CardViewModel(client: model.send.cardClient, currencies: model.send.state.balances.map(\.currency)))
            case .bills:
                BillPayView(model: BillPayViewModel(client: model.send.billsClient, wallet: model.send.walletClient, flags: flags, balance: model.send.state.balances.balance(in: .eur)))
            case .rateAlerts:
                RateAlertsView(model: RateAlertsViewModel(client: model.send.rateAlertsClient))
            case .savings:
                SavingsView(model: savingsModel())
            case .savingsAdd(let euros):
                SavingsView(model: savingsModel(), startAdding: euros ?? 0)
            case .familyPot:
                FamilyPotView(model: FamilyPotViewModel(client: model.send.potClient, wallet: model.send.walletClient))
            case .split:
                SplitView(model: SplitViewModel(split: model.send.splitClient, wallet: model.send.walletClient, recipients: model.send.state.recipients, balance: model.send.state.balances.balance(in: .eur), loadRecipients: {
                    await model.send.loadRecipientsIfNeeded()
                    return model.send.state.recipients
                }))
            case .recurring(let transfer):
                RecurringView(model: recurring, recipients: model.send.state.recipients, prefill: transfer)
            default:
                EmptyView()
            }
        }
        #if DEBUG
        // Design review: -DEBUG_SEND_STEP review|tracking drives Send to that step for a first-time recipient.
        .task {
            let args = ProcessInfo.processInfo.arguments
            guard let index = args.firstIndex(of: "-DEBUG_SEND_STEP"), args.indices.contains(index + 1) else { return }
            await model.send.loadRecipientsIfNeeded()
            await model.send.loadBalances()
            let tracking = args[index + 1] == "tracking"
            await openSend(tracking ? "1500" : "200", to: tracking ? model.send.state.recipients.first : model.send.state.recipients.last)
            while !model.send.state.canContinueFromAmount { try? await Task.sleep(for: .milliseconds(100)) }
            model.send.send(.continueFromAmount)
            while model.send.state.step != .review { try? await Task.sleep(for: .milliseconds(100)) }
            if args[index + 1] == "review" || tracking {
                model.send.send(.purposeSelected(.family))
            }
            if tracking {
                model.send.send(.acknowledgeRisk(true))
                model.send.send(.confirmSend)
            }
        }
        // Design review: -DEBUG_OPEN_ADD_MONEY 100 / -DEBUG_OPEN_CONVERT 100 open a flow with an amount typed.
        .task {
            let args = ProcessInfo.processInfo.arguments
            if ProcessInfo.processInfo.arguments.contains("-DEBUG_OPEN_SAVINGS") { sheet = .savings }
            if ProcessInfo.processInfo.arguments.contains("-DEBUG_OPEN_CHAT") { sheet = .chat(nil) }
            if ProcessInfo.processInfo.arguments.contains("-DEBUG_OPEN_MESSAGES") { await model.send.loadRecipientsIfNeeded(); if let mom = model.send.state.recipients.first { chatDestination = .recipient(mom) } }
            if ProcessInfo.processInfo.arguments.contains("-DEBUG_OPEN_RECURRING") { sheet = .recurring(nil) }
            if ProcessInfo.processInfo.arguments.contains("-DEBUG_OPEN_POT") { sheet = .familyPot }
            if ProcessInfo.processInfo.arguments.contains("-DEBUG_OPEN_BILLS") { await model.send.loadBalances(); sheet = .bills }
            if ProcessInfo.processInfo.arguments.contains("-DEBUG_OPEN_SPLIT") { sheet = .split }
            if ProcessInfo.processInfo.arguments.contains("-DEBUG_OPEN_CARD") { sheet = .card }
            if ProcessInfo.processInfo.arguments.contains("-DEBUG_OPEN_RATES") { sheet = .rateAlerts }
            for (flag, action) in [("-DEBUG_OPEN_ADD_MONEY", HomeAction.addMoney(.eur)), ("-DEBUG_OPEN_CONVERT", .convert(from: .eur))] {
                guard let index = args.firstIndex(of: flag) else { continue }
                await model.send.loadBalances()
                await handle(action)
                let digits = args.indices.contains(index + 1) ? args[index + 1] : ""
                switch walletFlow {
                case .addMoney(let flowModel): digits.compactMap(\.wholeNumberValue).forEach(flowModel.digit)
                case .convert(let flowModel): digits.compactMap(\.wholeNumberValue).forEach(flowModel.digit)
                case nil: break
                }
            }
        }
        #endif
        .fullScreenCover(item: $chatDestination) { destination in
            switch destination {
            case .recipient(let recipient):
                ChatPayThreadView(
                    model: ChatPayThreadViewModel(client: model.send.chatPayClient, transfers: model.send.transfersClient, bills: model.send.billsClient, recipientID: recipient.id),
                    fallbackTitle: recipient.displayName,
                    onOpenTransfer: { transfer in chatDestination = nil; self.sheet = .receipt(transfer) },
                    onSend: { chatDestination = nil; Task { await openSend(nil, to: recipient) } },
                    onApproveRequest: { request in
                        chatDestination = nil
                        Task { await openSend(String(request.amount.minorUnits / 100), to: recipient) }
                    }
                )
            case .group(let id, let title):
                ChatPayThreadView(
                    model: ChatPayThreadViewModel(client: model.send.chatPayClient, transfers: model.send.transfersClient, bills: model.send.billsClient, threadID: id),
                    fallbackTitle: title,
                    onOpenTransfer: { transfer in chatDestination = nil; self.sheet = .receipt(transfer) }
                )
            }
        }
        .fullScreenCover(item: $walletFlow) { flow in
            switch flow {
            case .addMoney(let flowModel): AddMoneyView(model: flowModel) { walletFlow = nil }
            case .convert(let flowModel): ConvertView(model: flowModel) { walletFlow = nil }
            }
        }
        .fullScreenCover(isPresented: $showsSend) {
            SendFlowView(model: model.send) { showsSend = false }
        }
    }
}

struct FrozenNoticeView: View {
    var body: some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Ph(.warning, .fill, size: 32).foregroundStyle(BColor.danger)
            Text("Your account is frozen").bFont(.largeTitle).foregroundStyle(BColor.textPrimary)
            Text("Sending and adding money are paused. Go to Settings, then Security, to unfreeze.")
                .bFont(.body).foregroundStyle(BColor.textSecondary)
            Spacer()
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(BSpacing.lg)
        .background(BColor.background)
    }
}
