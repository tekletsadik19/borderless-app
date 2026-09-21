import BorderlessNetworking
import Foundation
import Observation

/// The clients the Send flow talks to.
struct SendDependencies {
    let quotes: any QuotesClient
    let recipients: any RecipientsClient
    let transfers: any TransfersClient
    let wallet: any WalletClient

    /// The simulator build starts with a lived-in account so every screen has
    /// something to show; `-EMPTY_STATE` starts a brand-new sender instead.
    static func stubs(arguments: [String] = ProcessInfo.processInfo.arguments) -> SendDependencies {
        let empty = arguments.contains("-EMPTY_STATE")
        let people = empty ? [] : StubRecipientsClient.demoRecipients
        return SendDependencies(
            quotes: StubQuotesClient(),
            recipients: StubRecipientsClient(seed: people),
            transfers: StubTransfersClient(seed: StubTransfersClient.demoHistory(recipients: people)),
            wallet: StubWalletClient(seed: empty ? [] : StubWalletClient.demoBalances)
        )
    }
}

@MainActor
@Observable
final class SendViewModel {
    private(set) var state: SendState
    private let deps: SendDependencies
    private let now: @Sendable () -> Date
    private var tracking: Task<Void, Never>?

    /// Every transfer, newest first: history from the server plus any sent
    /// this session, kept live while one is in flight.
    private(set) var transfers: [Transfer] = []
    private var historyLoaded = false

    /// The most recent transfer, kept after the flow closes so Home can show it.
    var latestTransfer: Transfer? { transfers.first }

    /// A transfer that has not finished yet, if any.
    var activeTransfer: Transfer? { transfers.first { !$0.status.isTerminal } }

    func loadHistoryIfNeeded(force: Bool = false) async {
        guard force || !historyLoaded else { return }
        if let list = try? await deps.transfers.history() {
            historyLoaded = true
            for transfer in list where !transfers.contains(where: { $0.id == transfer.id }) { upsert(transfer) }
        }
    }

    private func upsert(_ transfer: Transfer) {
        if let index = transfers.firstIndex(where: { $0.id == transfer.id }) { transfers[index] = transfer } else { transfers.append(transfer) }
        transfers.sort { $0.createdAt > $1.createdAt }
    }

    init(deps: SendDependencies, state: SendState = SendState(), now: @escaping @Sendable () -> Date = Date.init) {
        self.deps = deps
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
        guard let effect = SendState.reduce(&state, action) else { return }
        Task { await run(effect) }
    }

    /// Home shows recent recipients, so load them without opening the flow.
    func loadRecipientsIfNeeded() async {
        guard !state.recipientsLoaded else { return }
        if case .success(let list) = await attempt(RecipientError.network, { try await self.deps.recipients.list() }) {
            send(.recipientsLoaded(.success(list)))
        }
    }

    /// The wallet the Add money and Convert flows talk to.
    var walletClient: any WalletClient { deps.wallet }

    func loadBalances() async {
        if let list = try? await deps.wallet.balances() { send(.balancesLoaded(list)) }
    }

    /// Start a fresh transfer, keeping the recipients and balances already loaded.
    func reset() {
        tracking?.cancel()
        var fresh = SendState()
        fresh.recipients = state.recipients
        fresh.recipientsLoaded = state.recipientsLoaded
        fresh.balances = state.balances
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
        case .createTransfer(let key, let quote, let recipient):
            send(.transferCreated(await attempt(TransferError.network) {
                try await self.deps.transfers.create(idempotencyKey: key, quote: quote, recipient: recipient)
            }))
        case .track(let transfer):
            upsert(transfer)
            // Paid from a balance: take it out now, then show the new figure.
            if state.balances.balance(in: state.currency) >= transfer.send.minorUnits {
                try? await deps.wallet.debit(transfer.send, reference: transfer.id)
                await loadBalances()
            }
            tracking?.cancel()
            tracking = Task { [weak self] in
                guard let self else { return }
                for await update in self.deps.transfers.updates(for: transfer) {
                    self.upsert(update)
                    self.send(.transferUpdated(update))
                }
            }
        }
    }

    private func attempt<T: Sendable, E: Error & Sendable>(_ fallback: E, _ work: @Sendable () async throws -> T) async -> Result<T, E> {
        do { return .success(try await work()) } catch let error as E { return .failure(error) } catch { return .failure(fallback) }
    }
}
