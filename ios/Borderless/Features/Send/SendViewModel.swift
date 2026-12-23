import BorderlessNetworking
import Foundation
import Observation

/// The clients the Send flow talks to.
struct SendDependencies {
    let quotes: any QuotesClient
    let recipients: any RecipientsClient
    let transfers: any TransfersClient
    let wallet: any WalletClient
    var security: any AccountSecurityClient = StubAccountSecurityClient()
    var split: any SplitClient = StubSplitClient()
    var pot: any FamilyPotClient = StubFamilyPotClient()
    var bills: any BillPayClient = StubBillPayClient()
    var chatPay: any ChatPayClient = StubChatPayClient(recipients: [])
    var card: any CardClient = StubCardClient(wallet: StubWalletClient())
    var membership: any MembershipClient = StubMembershipClient()
    var savings: any SavingsClient = StubSavingsClient.demo()
    var growth: any GrowthClient = StubGrowthClient()
    var recurring: any RecurringClient = StubRecurringClient()
    var rateAlerts: any RateAlertsClient = StubRateAlertsClient()

    /// The simulator build starts with a lived-in account so every screen has
    /// something to show; `-EMPTY_STATE` starts a brand-new sender instead.
    /// `wallet`, `savings`, `quotes` and `transfers` replace the simulated ones when
    /// the app talks to the real services; the other clients that spend from the
    /// wallet follow it. Real `quotes` and `transfers` only make sense together
    /// with the real `wallet`, which is what the transfer is paid from.
    static func stubs(arguments: [String] = ProcessInfo.processInfo.arguments, wallet realWallet: (any WalletClient)? = nil, savings realSavings: (any SavingsClient)? = nil, quotes realQuotes: (any QuotesClient)? = nil, transfers realTransfers: ((any RecipientsClient) -> any TransfersClient)? = nil, recipients realRecipients: (any RecipientsClient)? = nil, bills realBills: (any BillPayClient)? = nil, growth realGrowth: (any GrowthClient)? = nil, scheduler realScheduler: ((any RecipientsClient, any QuotesClient) -> any (RecurringClient & RateAlertsClient))? = nil) -> SendDependencies {
        let empty = arguments.contains("-EMPTY_STATE")
        let people = empty ? [] : StubRecipientsClient.demoRecipients
        // One gate for all of them: a freeze holds no matter which call is made.
        // The simulated server remembers a freeze across launches, like the real one would.
        let gate = AccountGate(frozen: UserDefaults.standard.bool(forKey: "accountFrozen"))
        let wallet: any WalletClient = realWallet ?? StubWalletClient(seed: empty ? [] : StubWalletClient.demoBalances, gate: gate)
        var history = StubTransfersClient.demoHistory(recipients: people)
        var chatPeople = people
        #if DEBUG
        // Design review: -DEBUG_LIVE_TRANSFER puts a transfer in flight on Home
        // (and drops the family request that would outrank it there).
        if arguments.contains("-DEBUG_LIVE_TRANSFER"), let first = people.first {
            chatPeople = []
            let quote = StubQuotesClient.compute(send: .eur(20_000))
            history.append(Transfer(id: "demo-live", status: .payoutPending, send: .eur(20_000), receive: quote.receive, recipientName: first.displayName, createdAt: Date()))
        }
        #endif
        let membershipGate = MembershipGate()
        let recipients: any RecipientsClient = realRecipients ?? StubRecipientsClient(seed: people)
        let quotes: any QuotesClient = realQuotes ?? StubQuotesClient(membership: membershipGate)
        let scheduler = realScheduler?(recipients, quotes)
        return SendDependencies(
            quotes: quotes,
            recipients: recipients,
            transfers: realTransfers?(recipients) ?? StubTransfersClient(seed: history, gate: gate),
            wallet: wallet,
            security: StubAccountSecurityClient(gate: gate),
            split: StubSplitClient(gate: gate),
            pot: StubFamilyPotClient(seed: empty ? nil : StubFamilyPotClient.demoPot(), gate: gate),
            bills: realBills ?? StubBillPayClient(gate: gate),
            chatPay: StubChatPayClient(recipients: chatPeople),
            card: StubCardClient(wallet: wallet),
            membership: StubMembershipClient(gate: membershipGate),
            // -DEBUG_SAVINGS_EMPTY: a funded wallet with nothing in Savings yet (the invitation card).
            savings: realSavings ?? (empty || arguments.contains("-DEBUG_SAVINGS_EMPTY") ? StubSavingsClient(gate: gate) : StubSavingsClient.demo(gate: gate)),
            growth: realGrowth ?? StubGrowthClient(),
            recurring: scheduler ?? StubRecurringClient(),
            rateAlerts: scheduler ?? StubRateAlertsClient()
        )
    }
}

@MainActor
@Observable
final class SendViewModel {
    private(set) var state: SendState
    private let deps: SendDependencies
    private let now: @Sendable () -> Date
    private let notifier: any TransferNotifier
    private var tracking: Task<Void, Never>?

    /// Every transfer, newest first: history from the server plus any sent
    /// this session, kept live while one is in flight.
    private(set) var transfers: [Transfer] = []
    /// False until the history has answered once, so Home can tell "still loading" from "no transfers".
    private(set) var historyLoaded = false

    /// Top-ups, conversions and refunds, newest first (#24).
    private(set) var walletEntries: [WalletEntry] = []

    /// The most recent transfer, kept after the flow closes so Home can show it.
    var latestTransfer: Transfer? { transfers.first }

    /// A transfer that has not finished yet, if any.
    var activeTransfer: Transfer? { transfers.first { !$0.status.isTerminal } }

    func loadHistoryIfNeeded(force: Bool = false) async {
        guard force || !historyLoaded else { return }
        if let list = try? await deps.transfers.history() {
            historyLoaded = true
            for transfer in list where !transfers.contains(where: { $0.id == transfer.id }) { upsert(transfer) }
            send(.sentBeforeLoaded(Set(transfers.filter { $0.status == .completed }.map(\.recipientName))))
        }
    }

    /// Stops a transfer from outside the Send flow: the Live Activity's Cancel
    /// button. Only works until payout starts; true when it was stopped.
    @discardableResult
    func cancelFromOutside(transferID: String) async -> Bool {
        await loadHistoryIfNeeded()
        guard let transfer = transfers.first(where: { $0.id == transferID }), transfer.status.canCancel else { return false }
        let result = await attempt(TransferError.network) { try await self.deps.transfers.cancel(transfer) }
        guard case .success(let cancelled) = result else { return false }
        upsert(cancelled)
        await settleRefund(cancelled)
        await notifier.transferChanged(cancelled)
        // Keep the tracker in step if the flow is open on this transfer.
        if state.transfer?.id == cancelled.id { send(.transferCancelled(result)) }
        return true
    }

    /// A transfer paid from the balance that ends refunded or cancelled gets
    /// its money back. The reference makes a repeat harmless.
    private func settleRefund(_ transfer: Transfer) async {
        guard transfer.payIn == .wallet, transfer.status == .refunded || transfer.status == .cancelled else { return }
        // A server that funds transfers from the wallet gives the money back itself: just show it.
        if !deps.transfers.settlesWalletItself { try? await deps.wallet.refund(transfer.send, reference: "refund-\(transfer.id)") }
        await loadBalances()
    }

    private func upsert(_ transfer: Transfer) {
        if let index = transfers.firstIndex(where: { $0.id == transfer.id }) { transfers[index] = transfer } else { transfers.append(transfer) }
        transfers.sort { $0.createdAt > $1.createdAt }
    }

    init(deps: SendDependencies, state: SendState = SendState(), notifier: any TransferNotifier = NoopTransferNotifier(), now: @escaping @Sendable () -> Date = Date.init) {
        self.deps = deps
        self.notifier = notifier
        var state = state
        state.walletOnly = deps.transfers.settlesWalletItself
        self.state = state
        self.now = now
        #if DEBUG
        // Design review only: -DEBUG_AMOUNT 200 types an amount on launch.
        let args = ProcessInfo.processInfo.arguments
        if let index = args.firstIndex(of: "-DEBUG_AMOUNT"), args.indices.contains(index + 1) {
            for character in args[index + 1] {
                if let digit = character.wholeNumberValue { send(.amountDigit(digit)) } else if character == "." { send(.amountDecimal) }
            }
        }
        #endif
    }

    func send(_ action: SendAction) {
        let before = state.recipients
        let effect = SendState.reduce(&state, action)
        if state.recipients != before { onRecipientsChanged?(state.recipients) }
        guard let effect else { return }
        Task { await run(effect) }
    }

    /// Told whenever the saved recipients change, so Spotlight and Siri can follow.
    var onRecipientsChanged: (@MainActor ([Recipient]) -> Void)?

    /// Home shows recent recipients, so load them without opening the flow.
    func loadRecipientsIfNeeded() async {
        guard !state.recipientsLoaded else { return }
        if case .success(let list) = await attempt(RecipientError.network, { try await self.deps.recipients.list() }) {
            send(.recipientsLoaded(.success(list)))
        }
    }

    /// The wallet the Add money and Convert flows talk to.
    var walletClient: any WalletClient { deps.wallet }
    var splitClient: any SplitClient { deps.split }
    var potClient: any FamilyPotClient { deps.pot }
    var billsClient: any BillPayClient { deps.bills }
    var growthClient: any GrowthClient { deps.growth }
    var recurringClient: any RecurringClient { deps.recurring }
    var rateAlertsClient: any RateAlertsClient { deps.rateAlerts }
    var savingsClient: any SavingsClient { deps.savings }
    var chatPayClient: any ChatPayClient { deps.chatPay }
    var transfersClient: any TransfersClient { deps.transfers }
    var cardClient: any CardClient { deps.card }
    var quotesClient: any QuotesClient { deps.quotes }
    var membershipClient: any MembershipClient { deps.membership }

    /// The recipients client the Recipients tab manages saved people with.
    var recipientsClient: any RecipientsClient { deps.recipients }

    /// Sends the sender's answer to a review request. The transfer updates everywhere at once.
    func submitReview(_ transfer: Transfer, _ response: ReviewResponse) async -> Bool {
        do {
            let updated = try await deps.transfers.respond(to: transfer, with: response)
            upsert(updated)
            send(.transferUpdated(updated))
            return true
        } catch {
            return false
        }
    }

    /// Re-reads the saved recipients so Home, Send and the Recipients tab agree.
    func reloadRecipients() async {
        if case .success(let list) = await attempt(RecipientError.network, { try await self.deps.recipients.list() }) {
            send(.recipientsLoaded(.success(list)))
        }
    }

    func loadBalances() async {
        if let list = try? await deps.wallet.balances() { send(.balancesLoaded(list)) }
        if let list = try? await deps.wallet.entries() { walletEntries = list }
    }

    /// Start a fresh transfer, keeping the recipients and balances already loaded.
    func reset() {
        tracking?.cancel()
        var fresh = SendState()
        fresh.recipients = state.recipients
        fresh.recipientsLoaded = state.recipientsLoaded
        fresh.balances = state.balances
        fresh.balancesLoaded = state.balancesLoaded
        fresh.sentBefore = state.sentBefore
        fresh.walletOnly = state.walletOnly
        state = fresh
    }

    private func run(_ effect: SendEffect) async {
        switch effect {
        case .fetchQuote(let money, let seq):
            // Debounce: only the latest keystroke's request goes out.
            try? await Task.sleep(for: .milliseconds(250))
            guard seq == state.quoteSeq else { return }
            send(.quoteLoaded(await attempt(QuoteError.network) { try await self.deps.quotes.getQuote(send: money) }, seq: seq))
        case .loadRecipients:
            send(.recipientsLoaded(await attempt(RecipientError.network) { try await self.deps.recipients.list() }))
        case .checkName(let rail, let reference):
            send(.nameChecked(await attempt(RecipientError.network) { try await self.deps.recipients.checkName(rail: rail, accountReference: reference) }, reference: reference))
        case .addRecipient(let rail, let reference, let displayName, let resolved):
            send(.recipientAdded(await attempt(RecipientError.network) {
                try await self.deps.recipients.add(rail: rail, accountReference: reference, displayName: displayName, confirmedResolvedName: resolved)
            }))
        case .lockRate(let quoteID):
            let result = await attempt(QuoteError.network) { try await self.deps.quotes.lockRate(quoteID: quoteID) }
            send(.rateLocked(result, at: now()))
        case .createTransfer(let key, let quote, let recipient, let purpose, let payIn):
            let result = await attempt(TransferError.network) {
                try await self.deps.transfers.create(idempotencyKey: key, quote: quote, recipient: recipient, purpose: purpose, payIn: payIn)
            }
            if case .success(let transfer) = result {
                await deps.chatPay.postTransferCard(transferID: transfer.id, recipientID: recipient.id)
            }
            send(.transferCreated(result))
        case .cancel(let transfer):
            let result = await attempt(TransferError.network) { try await self.deps.transfers.cancel(transfer) }
            if case .success(let cancelled) = result {
                upsert(cancelled)
                await settleRefund(cancelled)
            }
            send(.transferCancelled(result))
        case .track(let transfer):
            upsert(transfer)
            // Right after the first send is when a status alert makes sense to ask for.
            _ = await notifier.requestPermissionIfNeeded()
            // Paid from a balance: take it out now, then show the new figure.
            if transfer.payIn == .wallet {
                // A server that funds transfers itself has already taken the money: just show it.
                if !deps.transfers.settlesWalletItself { try? await deps.wallet.debit(transfer.send, reference: transfer.id) }
                await loadBalances()
            }
            tracking?.cancel()
            tracking = Task { [weak self] in
                guard let self else { return }
                for await update in self.deps.transfers.updates(for: transfer) {
                    self.upsert(update)
                    await self.settleRefund(update)
                    // The server moves the money as the transfer goes: a failure gives it back.
                    if self.deps.transfers.settlesWalletItself { await self.loadBalances() }
                    await self.notifier.transferChanged(update)
                    self.send(.transferUpdated(update))
                }
            }
        }
    }

    private func attempt<T: Sendable, E: Error & Sendable>(_ fallback: E, _ work: @Sendable () async throws -> T) async -> Result<T, E> {
        do { return .success(try await work()) } catch let error as E { return .failure(error) } catch { return .failure(fallback) }
    }
}
