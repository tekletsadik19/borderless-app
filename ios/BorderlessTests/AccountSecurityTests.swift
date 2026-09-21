import BorderlessNetworking
import XCTest
@testable import Borderless

final class AccountSecurityTests: XCTestCase {
    private func stack() -> (StubAccountSecurityClient, StubWalletClient, StubTransfersClient) {
        let gate = AccountGate()
        return (StubAccountSecurityClient(gate: gate), StubWalletClient(gate: gate), StubTransfersClient(step: .milliseconds(1), gate: gate))
    }

    func testFrozenAccountCannotMoveMoneyAnywhere() async throws {
        let (security, wallet, transfers) = stack()
        try await security.setFrozen(true)
        do { try await wallet.credit(.eur(1_000), method: .bank, reference: "a"); XCTFail() } catch { XCTAssertEqual(error as? WalletError, .accountFrozen) }
        do { try await wallet.convert(from: .eur(1_000), to: Currency.usd.money(1_000), reference: "b"); XCTFail() } catch { XCTAssertEqual(error as? WalletError, .accountFrozen) }
        do { try await wallet.debit(.eur(1_000), reference: "c"); XCTFail() } catch { XCTAssertEqual(error as? WalletError, .accountFrozen) }
        let quote = try await StubQuotesClient(latency: .zero).lockedQuote()
        do {
            _ = try await transfers.create(idempotencyKey: "k", quote: quote, recipient: StubRecipientsClient.demoRecipients[0], purpose: .family, payIn: .bank)
            XCTFail()
        } catch { XCTAssertEqual(error as? TransferError, .accountFrozen) }
    }

    func testUnfreezeRestoresAndIsAudited() async throws {
        let (security, wallet, _) = stack()
        try await security.setFrozen(true)
        try await security.setFrozen(false)
        try await wallet.debit(.eur(1_000), reference: "ok")
        let audit = await security.audit
        XCTAssertEqual(audit.map(\.kind), [.frozen, .unfrozen])
    }

    func testRemovingADeviceIsAuditedAndCurrentCannotBeRemoved() async throws {
        let (security, _, _) = stack()
        try await security.removeDevice(id: "ipad")
        var state = try await security.state()
        XCTAssertEqual(state.devices.map(\.id), ["this"])
        do { try await security.removeDevice(id: "this"); XCTFail() } catch { XCTAssertEqual(error as? SecurityError, .cannotRemoveCurrentDevice) }
        state = try await security.state()
        XCTAssertEqual(state.devices.count, 1)
        let audit = await security.audit
        XCTAssertEqual(audit.map(\.kind), [.deviceRemoved("ipad")])
    }
}

private extension StubQuotesClient {
    func lockedQuote() async throws -> Quote {
        let q = try await getQuote(send: .eur(10_000))
        return try await lockRate(quoteID: q.id)
    }
}
