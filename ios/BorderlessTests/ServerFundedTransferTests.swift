import BorderlessNetworking
import XCTest
@testable import Borderless

/// When the server pays a transfer from the wallet (and gives the money back if
/// it fails), the app must not also move the balance: it would count twice.
@MainActor
final class ServerFundedTransferTests: XCTestCase {
    /// Records the balance moves a transfer asks the app's wallet client to make.
    private final class SpyWallet: WalletClient, @unchecked Sendable {
        private let lock = NSLock()
        private var _refunds: [String] = []
        private var _debits: [String] = []
        private var _reads = 0
        var balanceReads: Int { lock.withLock { _reads } }
        var refunds: [String] { lock.withLock { _refunds } }
        var debits: [String] { lock.withLock { _debits } }
        func balances() async throws -> [Balance] { lock.withLock { _reads += 1 }; return [Balance(currency: .eur, minorUnits: 10_000)] }
        func entries() async throws -> [WalletEntry] { [] }
        func debit(_ money: Money, reference: String) async throws { lock.withLock { _debits.append(reference) } }
        func credit(_ money: Money, method: TopUpMethod, reference: String) async throws {}
        func refund(_ money: Money, reference: String) async throws { lock.withLock { _refunds.append(reference) } }
        func convert(from: Money, to: Money, reference: String) async throws {}
        func moveToSavings(_ money: Money, reference: String) async throws {}
        func returnFromSavings(_ money: Money, reference: String) async throws {}
    }

    /// The simulated client, but one that says the server funds transfers.
    private struct ServerFunded: TransfersClient {
        let inner: StubTransfersClient
        var settlesWalletItself: Bool { true }
        func create(idempotencyKey: String, quote: Quote, recipient: Recipient, purpose: TransferPurpose, payIn: PayInMethod) async throws -> Transfer {
            try await inner.create(idempotencyKey: idempotencyKey, quote: quote, recipient: recipient, purpose: purpose, payIn: payIn)
        }
        func cancel(_ transfer: Transfer) async throws -> Transfer { try await inner.cancel(transfer) }
        func respond(to transfer: Transfer, with response: ReviewResponse) async throws -> Transfer { try await inner.respond(to: transfer, with: response) }
        func updates(for transfer: Transfer) -> AsyncStream<Transfer> { inner.updates(for: transfer) }
        func history() async throws -> [Transfer] { try await inner.history() }
    }

    private let paidFromBalance = Transfer(id: "t1", status: .payInPending, send: .eur(2_000), receive: .etb(330_000), recipientName: "Mom", createdAt: Date(), payIn: .wallet)

    private func model(wallet: SpyWallet, serverFunded: Bool) -> SendViewModel {
        let stub = StubTransfersClient(step: .milliseconds(5), holdDuration: .milliseconds(20), seed: [paidFromBalance])
        let deps = SendDependencies(
            quotes: StubQuotesClient(latency: .zero), recipients: StubRecipientsClient(latency: .zero),
            transfers: serverFunded ? ServerFunded(inner: stub) : stub, wallet: wallet
        )
        return SendViewModel(deps: deps)
    }

    func testTheAppGivesBackACancelledTransfersMoneyWhenItTookIt() async {
        let wallet = SpyWallet()
        let stopped = await model(wallet: wallet, serverFunded: false).cancelFromOutside(transferID: "t1")
        XCTAssertTrue(stopped)
        XCTAssertEqual(wallet.refunds, ["refund-t1"], "the simulated flow still moves the balance itself")
    }

    func testAServerThatFundedItGivesTheMoneyBackItself() async {
        let wallet = SpyWallet()
        let stopped = await model(wallet: wallet, serverFunded: true).cancelFromOutside(transferID: "t1")
        XCTAssertTrue(stopped)
        XCTAssertTrue(wallet.refunds.isEmpty, "a second refund would hand the sender the money twice")
        XCTAssertTrue(wallet.debits.isEmpty)
        XCTAssertGreaterThan(wallet.balanceReads, 0, "but the balance on screen must be reloaded to show the money back")
    }

    func testAServerFundedFlowOnlyOffersTheBalance_neverBankOrCard() {
        var state = SendState()
        state.balances = [Balance(currency: .eur, minorUnits: 10_000)]
        state.walletOnly = true
        state.amountText = "50"
        XCTAssertEqual(state.availablePayIns, [.wallet])
        state.amountText = "500"
        XCTAssertEqual(state.availablePayIns, [], "a balance that is too small is not topped up by bank or card at send time")
        XCTAssertFalse(state.canFund)
    }

    func testTheSimulatedFlowStillOffersBankAndCard() {
        var state = SendState()
        state.balances = [Balance(currency: .eur, minorUnits: 10_000)]
        state.amountText = "500"
        XCTAssertEqual(state.availablePayIns, [.bank, .card])
        XCTAssertTrue(state.canFund)
    }
}
