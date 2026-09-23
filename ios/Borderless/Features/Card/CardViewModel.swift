import BorderlessNetworking
import Foundation
import Observation

@MainActor
@Observable
final class CardViewModel {
    private(set) var card: BorderlessCard?
    private(set) var transactions: [CardTransaction] = []
    private(set) var isLoading = false
    private(set) var failure = false

    private let client: any CardClient
    private let currencies: [Currency]

    init(client: any CardClient, currencies: [Currency]) {
        self.client = client
        self.currencies = currencies
    }

    func load() async {
        isLoading = true
        failure = false
        do {
            card = try await client.card()
            transactions = try await client.transactions()
        } catch {
            failure = true
        }
        isLoading = false
    }

    /// The wallet balance a new card would spend from: the sender's first
    /// held currency, or EUR if the wallet is empty.
    var defaultIssueCurrency: Currency { currencies.first ?? .eur }

    func issue() async {
        isLoading = true
        failure = false
        do {
            card = try await client.issue(currency: defaultIssueCurrency)
        } catch {
            failure = true
        }
        isLoading = false
    }

    func setFrozen(_ frozen: Bool) async {
        do {
            card = try await client.setFrozen(frozen)
        } catch {
            failure = true
        }
    }

    /// Exercises the simulated authorization path (#42): only the stub
    /// implements this, so it's a no-op against a real client.
    func simulatePurchase() async {
        guard let card, let stub = client as? StubCardClient else { return }
        let merchant = Self.demoMerchants.randomElement() ?? "Café"
        let amount = Money(minorUnits: Int64.random(in: 300...4_500), currency: card.currency.code)
        do {
            _ = try await stub.simulatePurchase(merchant: merchant, amount: amount)
            transactions = try await client.transactions()
        } catch {
            failure = true
        }
    }

    private static let demoMerchants = ["Café Nord", "Metro transit", "Grocery market", "Pharmacy", "Coffee roastery"]
}
