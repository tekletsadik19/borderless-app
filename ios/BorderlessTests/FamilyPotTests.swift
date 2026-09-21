import BorderlessNetworking
import XCTest
@testable import Borderless

final class FamilyPotTests: XCTestCase {
    private func client() -> StubFamilyPotClient { StubFamilyPotClient(seed: StubFamilyPotClient.demoPot()) }

    func testContributionIsVisibleToEveryoneAndRaisesTheBalance() async throws {
        let pot = try await client().contribute(.eur(5_000), memberID: "sara", key: "k1")
        XCTAssertEqual(pot.balance.minorUnits, 40_000)
        XCTAssertEqual(pot.entries.first?.memberName, "Sara")
        XCTAssertEqual(pot.entries.first?.kind, .contribution)
    }

    func testRetryingAContributionCountsOnce() async throws {
        let c = client()
        _ = try await c.contribute(.eur(5_000), memberID: "sara", key: "same")
        let pot = try await c.contribute(.eur(5_000), memberID: "sara", key: "same")
        XCTAssertEqual(pot.balance.minorUnits, 40_000)
    }

    func testOnlyPermittedMembersCanPayOut() async throws {
        let c = client()
        do { _ = try await c.payOut(.eur(1_000), memberID: "sara", key: "a"); XCTFail() } catch { XCTAssertEqual(error as? PotError, .notAllowed) }
        let pot = try await c.payOut(.eur(10_000), memberID: "dawit", key: "b")
        XCTAssertEqual(pot.balance.minorUnits, 25_000)
        XCTAssertEqual(pot.entries.first?.kind, .payout)
    }

    func testCannotPayOutMoreThanThePotHolds() async throws {
        do { _ = try await client().payOut(.eur(99_999), memberID: "dawit", key: "a"); XCTFail() } catch { XCTAssertEqual(error as? PotError, .insufficientFunds) }
    }

    func testOnlyTheOwnerManagesRolesAndOwnerRoleCannotBeGivenAway() async throws {
        let c = client()
        let pot = try await c.setRole(memberID: "sara", role: .withdrawer)
        XCTAssertEqual(pot.members.first { $0.id == "sara" }?.role, .withdrawer)
        do { _ = try await c.setRole(memberID: "sara", role: .owner); XCTFail() } catch { XCTAssertEqual(error as? PotError, .notAllowed) }
    }

    func testFrozenAccountCannotContributeOrPayOut() async throws {
        let c = StubFamilyPotClient(seed: StubFamilyPotClient.demoPot(), gate: AccountGate(frozen: true))
        do { _ = try await c.contribute(.eur(1_000), memberID: "me", key: "a"); XCTFail() } catch { XCTAssertEqual(error as? PotError, .notAllowed) }
        do { _ = try await c.payOut(.eur(1_000), memberID: "me", key: "b"); XCTFail() } catch { XCTAssertEqual(error as? PotError, .notAllowed) }
    }

    func testCreateMakesTheCreatorOwnerAndIsIdempotent() async throws {
        let c = StubFamilyPotClient()
        let a = try await c.create(name: "Care", beneficiary: "Mom", key: "k")
        let b = try await c.create(name: "Care", beneficiary: "Mom", key: "k2")
        XCTAssertEqual(a.id, b.id)
        XCTAssertEqual(a.members.first?.role, .owner)
        XCTAssertEqual(a.balance.minorUnits, 0)
    }
}
