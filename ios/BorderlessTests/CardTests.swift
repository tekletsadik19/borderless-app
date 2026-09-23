import BorderlessNetworking
import XCTest
@testable import Borderless

final class CardTests: XCTestCase {
    func testIssuingACardIsIdempotent() async throws {
        let wallet = StubWalletClient(seed: [Balance(currency: .eur, minorUnits: 100_000)])
        let client = StubCardClient(wallet: wallet, latency: .zero)
        let first = try await client.issue(currency: .eur)
        let second = try await client.issue(currency: .usd)
        XCTAssertEqual(first.id, second.id, "re-issuing returns the same card, not a second one")
        XCTAssertEqual(second.currency, .eur, "the currency from the first issue wins")
    }

    func testFreezingBlocksASimulatedPurchase() async throws {
        let wallet = StubWalletClient(seed: [Balance(currency: .eur, minorUnits: 100_000)])
        let client = StubCardClient(wallet: wallet, latency: .zero)
        _ = try await client.issue(currency: .eur)
        _ = try await client.setFrozen(true)
        do {
            _ = try await client.simulatePurchase(merchant: "Café", amount: .eur(500))
            XCTFail("a frozen card should decline")
        } catch CardError.frozen {
            // expected
        }
    }

    func testASimulatedPurchaseDebitsTheCardsWalletBalance() async throws {
        let wallet = StubWalletClient(seed: [Balance(currency: .eur, minorUnits: 100_000)])
        let client = StubCardClient(wallet: wallet, latency: .zero)
        _ = try await client.issue(currency: .eur)
        _ = try await client.simulatePurchase(merchant: "Café", amount: .eur(1_500))
        let balances = try await wallet.balances()
        XCTAssertEqual(balances.balance(in: .eur), 98_500)
        let transactions = try await client.transactions()
        XCTAssertEqual(transactions.first?.merchant, "Café")
        XCTAssertEqual(transactions.first?.money, .eur(1_500))
    }

    func testNoCardMeansNoPurchase() async throws {
        let wallet = StubWalletClient(seed: [Balance(currency: .eur, minorUnits: 100_000)])
        let client = StubCardClient(wallet: wallet, latency: .zero)
        do {
            _ = try await client.simulatePurchase(merchant: "Café", amount: .eur(500))
            XCTFail("no card should mean no purchase")
        } catch CardError.notIssued {
            // expected
        }
    }
}
