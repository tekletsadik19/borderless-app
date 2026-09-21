import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// The signed-in app shell. A native TabView so the bar automatically
/// gets the current OS chrome (including the floating glass bar on iOS 26).
struct MainTabView: View {
    let model: AppModel
    @State private var selection = ProcessInfo.processInfo.arguments.contains("-DEBUG_TAB_SETTINGS") ? Tab.settings : Tab.home
    @State private var showsSend = ProcessInfo.processInfo.arguments.contains("-DEBUG_OPEN_SEND")
    private let flags = FeatureFlags()
    @State private var sheet: HomeSheet?
    @AppStorage("accountFrozen") private var frozen = false
    @State private var walletFlow: WalletFlow?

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
        case activity
        case receipt(Transfer)
        case frozen

        var id: String {
            switch self {
            case .comingSoon: "soon"
            case .activity: "activity"
            case .frozen: "frozen"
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

    /// Opens Send, pre-typing the amount picked on Home.
    private func openSend(_ amountText: String?, to recipient: Recipient? = nil, from currency: Currency = .eur) {
        guard !frozen else { sheet = .frozen; return }
        model.send.reset()
        model.send.send(.sourceSelected(currency))
        model.send.send(.preferRecipient(recipient))
        for character in amountText ?? "" {
            if let digit = character.wholeNumberValue { model.send.send(.amountDigit(digit)) }
        }
        showsSend = true
    }

    /// Routes what Home asks for. Only Send and Recipients exist so far; the
    /// rest say so honestly instead of dead-ending.
    private func handle(_ action: HomeAction) {
        // A frozen account can't move money; everything else still works.
        switch action {
        case .send, .addMoney, .convert where frozen:
            sheet = .frozen
            return
        default: break
        }
        switch action {
        case .send(let amountText, let recipient, let currency): openSend(amountText, to: recipient, from: currency)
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
        case .addRecipient: selection = .recipients
        case .verify: sheet = .comingSoon("Identity verification")
        case .invite: sheet = .comingSoon("Invite friends")
        case .notifications: sheet = .comingSoon("Notifications")
        case .help: sheet = .comingSoon("Help")
        case .allActivity: sheet = .activity
        case .openTransfer(let transfer): sheet = .receipt(transfer)
        case .service(let service): sheet = .comingSoon(service.title)
        }
    }

    /// Repeats a past transfer: same person, same amount.
    private func sendAgain(_ transfer: Transfer) {
        let recipient = model.send.state.recipients.first { $0.displayName == transfer.recipientName }
        sheet = nil
        openSend(String(transfer.send.minorUnits / 100), to: recipient, from: transfer.send.asCurrency ?? .eur)
    }

    var body: some View {
        TabView(selection: $selection) {
            HomeView(send: model.send, verification: model.session?.verification ?? .notStarted, flags: flags, onAction: handle)
                .tabItem { tabLabel("Home", .house, selected: selection == .home) }
                .tag(Tab.home)
            Color.clear
                .tabItem { tabLabel("Send", .paperPlaneTilt, selected: selection == .send) }
                .tag(Tab.send)
            ComingSoonView(title: "Recipients")
                .tabItem { tabLabel("Recipients", .users, selected: selection == .recipients) }
                .tag(Tab.recipients)
            SettingsView(model: model, flags: flags)
                .tabItem { tabLabel("Settings", .gear, selected: selection == .settings) }
                .tag(Tab.settings)
        }
        .tint(BColor.accent)
        // Send is a task, not a place: it opens over the tabs like Revolut's
        // send sheet and returns to wherever the user was.
        .onChange(of: selection) { previous, current in
            guard current == .send else { return }
            selection = previous == .send ? .home : previous
            showsSend = true
        }
        .sheet(item: $sheet) { sheet in
            switch sheet {
            case .comingSoon(let title):
                ComingSoonView(title: title).presentationDetents([.medium])
            case .frozen:
                FrozenNoticeView().presentationDetents([.medium])
            case .activity:
                ActivityView(transfers: model.send.transfers) { transfer in self.sheet = .receipt(transfer) }
            case .receipt(let transfer):
                TransferDetailView(transfer: transfer, onSendAgain: { sendAgain(transfer) }, onHelp: { self.sheet = .comingSoon("Help") })
                    .presentationDetents([.large])
            }
        }
        #if DEBUG
        // Design review: -DEBUG_OPEN_ADD_MONEY 100 / -DEBUG_OPEN_CONVERT 100 open a flow with an amount typed.
        .task {
            let args = ProcessInfo.processInfo.arguments
            for (flag, action) in [("-DEBUG_OPEN_ADD_MONEY", HomeAction.addMoney(.eur)), ("-DEBUG_OPEN_CONVERT", .convert(from: .eur))] {
                guard let index = args.firstIndex(of: flag) else { continue }
                await model.send.loadBalances()
                handle(action)
                let digits = args.indices.contains(index + 1) ? args[index + 1] : ""
                switch walletFlow {
                case .addMoney(let flowModel): digits.compactMap(\.wholeNumberValue).forEach(flowModel.digit)
                case .convert(let flowModel): digits.compactMap(\.wholeNumberValue).forEach(flowModel.digit)
                case nil: break
                }
            }
        }
        #endif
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
