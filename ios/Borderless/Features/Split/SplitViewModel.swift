import BorderlessNetworking
import Foundation
import Observation

@MainActor @Observable
final class SplitViewModel {
    enum Mode { case percent, amount }
    enum Phase: Equatable { case setup, review, sending, done(SplitOutcome), failed }

    private(set) var recipients: [Recipient]
    private let loadRecipients: (() async -> [Recipient])?
    private(set) var phase: Phase = .setup
    private(set) var selected: [String] = []
    var mode: Mode = .percent
    var totalText = ""
    /// Weight per recipient: a percent, or whole euros in amount mode.
    private(set) var entries: [String: Int] = [:]
    /// Euro balance, so the review can say where the money comes from.
    let balance: Int64

    private let split: any SplitClient
    private let wallet: any WalletClient
    private let key = UUID().uuidString

    init(split: any SplitClient, wallet: any WalletClient, recipients: [Recipient], balance: Int64 = 0, loadRecipients: (() async -> [Recipient])? = nil) {
        self.loadRecipients = loadRecipients
        self.split = split
        self.wallet = wallet
        self.recipients = recipients
        self.balance = balance
    }

    var total: Money { .eur((Int64(totalText) ?? 0) * 100) }

    /// The people may not be loaded yet when the screen opens from Home.
    func load() async {
        guard recipients.isEmpty, let loadRecipients else { return }
        recipients = await loadRecipients()
    }

    func toggle(_ recipient: Recipient) {
        if let index = selected.firstIndex(of: recipient.id) { selected.remove(at: index); entries[recipient.id] = nil } else { selected.append(recipient.id) }
        // A change of people starts from an even split.
        evenSplit()
    }

    func evenSplit() {
        guard !selected.isEmpty else { return }
        let parts = SplitCalculator.divide(total: mode == .percent ? 100 : max(total.minorUnits / 100, 0), weights: selected.map { _ in 1 })
        for (id, part) in zip(selected, parts) { entries[id] = Int(part) }
    }

    func setMode(_ new: Mode) { mode = new; evenSplit() }
    func setTotal(_ text: String) { totalText = String(text.filter(\.isNumber).prefix(5)); if mode == .amount { evenSplit() } }
    func setEntry(_ id: String, _ text: String) { entries[id] = Int(text.filter(\.isNumber).prefix(5)) ?? 0 }

    private var people: [(id: String, name: String)] {
        selected.compactMap { id in recipients.first { $0.id == id }.map { ($0.id, $0.displayName) } }
    }

    var plan: SplitPlan {
        let weights = selected.map { entries[$0] ?? 0 }
        switch mode {
        case .percent:
            return SplitPlan.make(total: total, people: people, weights: weights)
        case .amount:
            // Typed amounts are used as they are, so a mismatch shows as "left to assign".
            let shares = zip(people, weights).map { SplitShare(recipientID: $0.0, recipientName: $0.1, send: .eur(Int64($1) * 100)) }
            return SplitPlan(total: total, shares: shares)
        }
    }

    /// Percent mode: how much of the 100% is still unassigned. Amount mode: euros.
    var leftToAssign: Int {
        switch mode {
        case .percent: 100 - selected.reduce(0) { $0 + (entries[$1] ?? 0) }
        case .amount: Int(total.minorUnits / 100) - selected.reduce(0) { $0 + (entries[$1] ?? 0) }
        }
    }

    var canReview: Bool { total.minorUnits > 0 && leftToAssign == 0 && plan.canConfirm && (mode == .amount || plan.isBalanced) }

    func review() { if canReview { phase = .review } }
    func back() { phase = .setup }

    /// One debit for the whole amount, then each failed share is returned on its own.
    func confirm() async {
        guard phase == .review else { return }
        let plan = plan
        phase = .sending
        do {
            try await wallet.debit(plan.total, reference: "split-\(key)")
            let outcome = try await split.send(plan, key: key)
            for result in outcome.results where result.status == .refunded {
                try? await wallet.refund(result.share.send, reference: "split-\(key)-\(result.id)")
            }
            phase = .done(outcome)
        } catch {
            try? await wallet.refund(plan.total, reference: "split-\(key)-all")
            phase = .failed
        }
    }
}
