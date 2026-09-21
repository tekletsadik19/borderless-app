import BorderlessNetworking
import Foundation
import Observation

/// The clients the Send flow talks to.
struct SendDependencies {
    let quotes: any QuotesClient
    let recipients: any RecipientsClient
    let transfers: any TransfersClient

    static func stubs() -> SendDependencies {
        SendDependencies(quotes: StubQuotesClient(), recipients: StubRecipientsClient(), transfers: StubTransfersClient())
    }
}

@MainActor
@Observable
final class SendViewModel {
    private(set) var state: SendState
    private let deps: SendDependencies
    private let now: @Sendable () -> Date
    private var tracking: Task<Void, Never>?

    /// The most recent transfer, kept after the flow closes so Home can show it.
    private(set) var latestTransfer: Transfer?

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

    /// Start a fresh transfer, keeping the recipients already loaded.
    func reset() {
        tracking?.cancel()
        var fresh = SendState()
        fresh.recipients = state.recipients
        fresh.recipientsLoaded = state.recipientsLoaded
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
            latestTransfer = transfer
            tracking?.cancel()
            tracking = Task { [weak self] in
                guard let self else { return }
                for await update in self.deps.transfers.updates(for: transfer) {
                    self.latestTransfer = update
                    self.send(.transferUpdated(update))
                }
            }
        }
    }

    private func attempt<T: Sendable, E: Error & Sendable>(_ fallback: E, _ work: @Sendable () async throws -> T) async -> Result<T, E> {
        do { return .success(try await work()) } catch let error as E { return .failure(error) } catch { return .failure(fallback) }
    }
}
