import BorderlessNetworking
import Foundation
import Observation

/// Savings: money you move out of your balance earns a variable rate while
/// it waits, and comes back whenever you like.
///
/// Money moves in two halves: the Savings service and the wallet. The order
/// is chosen so a failure never leaves money in neither place:
/// - **Into Savings:** Savings takes it first, then the wallet lets it go.
///   If the wallet then refuses, Savings hands it straight back.
/// - **Out of Savings:** Savings releases it first, then the wallet takes it.
///
/// A retry after a dropped connection reuses the same key, so it can never
/// move the money twice.
@MainActor
@Observable
final class SavingsViewModel {
    /// One try at a move. Repeating the same move reuses `key`.
    private struct Attempt: Equatable {
        let direction: SavingsDirection
        let money: Money
        let key: String
    }

    private let client: any SavingsClient
    private let wallet: any WalletClient
    private let balances: @MainActor () -> [Balance]
    private let reload: @MainActor () async -> Void
    /// Asks the person to confirm, with the reason to show. True means go ahead.
    private let confirm: @MainActor (String) async -> Bool
    private var attempt: Attempt?

    private(set) var overview: SavingsOverview?
    private(set) var isLoading = true
    private(set) var loadFailed = false
    private(set) var message: String?
    /// An amount to type into the add page the first time it opens (from Home's calculator).
    private(set) var pendingEuros: Int?

    init(client: any SavingsClient, wallet: any WalletClient,
         balances: @escaping @MainActor () -> [Balance] = { [] },
         reload: @escaping @MainActor () async -> Void = {},
         confirm: @escaping @MainActor (String) async -> Bool = { _ in true }) {
        self.confirm = confirm
        self.client = client
        self.wallet = wallet
        self.balances = balances
        self.reload = reload
    }

    /// What the wallet holds in euro, i.e. the most that can be added.
    var walletBalance: Money { .eur(balances().balance(in: .eur)) }
    var savingsBalance: Money { overview?.balance ?? .eur(0) }
    var isEmpty: Bool { (overview?.balance.minorUnits ?? 0) == 0 && (overview?.recentCredits.isEmpty ?? true) }

    func load() async {
        isLoading = overview == nil
        do {
            overview = try await client.overview()
            loadFailed = false
        } catch {
            loadFailed = overview == nil
        }
        isLoading = false
    }

    func clearMessage() { message = nil }

    func prefill(euros: Int?) { pendingEuros = euros }

    /// Hands over the pending amount once, so reopening the page later starts empty.
    func takePrefill() -> Int? {
        defer { pendingEuros = nil }
        return pendingEuros
    }

    /// Adds `euros` whole euro to Savings. Returns true once the money has moved.
    func moveIn(euros: Int64) async -> Bool {
        let money = Money.eur(euros * 100)
        guard euros > 0 else { return false }
        guard money.minorUnits <= walletBalance.minorUnits else {
            message = String(localized: "Your balance doesn't hold that much.")
            return false
        }
        guard await confirm(String(localized: "Confirm adding to Savings.")) else { return unconfirmed() }
        let attempt = attempt(for: .deposited, money)
        do {
            let result = try await client.moveIn(money, key: attempt.key)
            guard result.settled else { return fail(result.failure) }
            do {
                try await wallet.moveToSavings(money, reference: "savings-in-\(attempt.key)")
            } catch {
                // The wallet refused after Savings accepted: hand it straight back.
                _ = try? await client.moveOut(money, key: "\(attempt.key)-undo")
                self.attempt = nil
                message = error as? WalletError == .accountFrozen
                    ? String(localized: "Your account is on hold, so nothing can move right now.")
                    : String(localized: "Your balance doesn't hold that much.")
                return false
            }
            await finish()
            return true
        } catch {
            message = String(localized: "We couldn't reach Savings. Nothing was moved, so you can try again.")
            return false
        }
    }

    /// Takes `euros` whole euro out of Savings, back to the balance.
    func moveOut(euros: Int64) async -> Bool {
        let money = Money.eur(euros * 100)
        guard euros > 0 else { return false }
        guard money.minorUnits <= savingsBalance.minorUnits else {
            message = String(localized: "Savings doesn't hold that much.")
            return false
        }
        guard await confirm(String(localized: "Confirm withdrawing from Savings.")) else { return unconfirmed() }
        let attempt = attempt(for: .withdrawn, money)
        do {
            let result = try await client.moveOut(money, key: attempt.key)
            guard result.settled else { return fail(result.failure) }
            // Idempotent per reference, so repeating this after a hiccup never double-credits.
            try? await wallet.returnFromSavings(money, reference: "savings-out-\(attempt.key)")
            await finish()
            return true
        } catch {
            message = String(localized: "We couldn't reach Savings. Nothing was moved, so you can try again.")
            return false
        }
    }

    // MARK: Private

    private func attempt(for direction: SavingsDirection, _ money: Money) -> Attempt {
        if let current = attempt, current.direction == direction, current.money == money { return current }
        let fresh = Attempt(direction: direction, money: money, key: UUID().uuidString)
        attempt = fresh
        return fresh
    }

    private func unconfirmed() -> Bool {
        message = String(localized: "That wasn't confirmed, so nothing moved.")
        return false
    }

    private func finish() async {
        attempt = nil
        message = nil
        overview = try? await client.overview()
        await reload()
    }

    /// A refusal is final for this attempt: the next try is a new move.
    private func fail(_ failure: SavingsFailure?) -> Bool {
        attempt = nil
        message = switch failure {
        case .insufficientFunds: String(localized: "Savings doesn't hold that much.")
        case .partnerUnavailable: String(localized: "Savings is busy right now. Your money hasn't moved. Try again in a moment.")
        case .declined: String(localized: "That move was declined. Your money hasn't moved.")
        case .frozen: String(localized: "Your account is on hold, so nothing can move right now.")
        case .other, nil: String(localized: "That didn't go through. Your money hasn't moved.")
        }
        return false
    }
}

/// How Savings figures read on screen.
enum SavingsFormat {
    /// About what `balance` earns in a year at `annualBasisPoints`, floored to the cent.
    /// An illustration at today's rate, never a promise: always show it as variable.
    static func yearlyEstimate(balance: Money, annualBasisPoints: Int) -> Money {
        guard balance.minorUnits > 0, annualBasisPoints > 0 else { return Money(minorUnits: 0, currency: balance.currency) }
        let (product, overflow) = balance.minorUnits.multipliedReportingOverflow(by: Int64(annualBasisPoints))
        return Money(minorUnits: overflow ? Int64.max / 10_000 : product / 10_000, currency: balance.currency)
    }

    /// The one-tap amounts that fit within `limitEuros`.
    static func presets(limitEuros: Int64) -> [Int] {
        Currency.eur.presets.filter { Int64($0) <= limitEuros }
    }

    /// "3.00%" for 300 basis points, in the reader's own number format.
    static func rate(_ overview: SavingsOverview, locale: Locale) -> String {
        overview.ratePercent.formatted(.number.precision(.fractionLength(2)).locale(locale)) + "%"
    }
}
