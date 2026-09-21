import BorderlessNetworking
import SnapshotTesting
import SwiftUI
import XCTest
@testable import Borderless

@MainActor
final class RewardsTests: XCTestCase {
    func testStubIsDeterministic() async throws {
        let a = StubGrowthClient(latency: .zero), b = StubGrowthClient(latency: .zero)
        let (ia, ib) = try await (a.inviteInfo(), b.inviteInfo())
        XCTAssertEqual(ia, ib)
        let (ra, rb) = try await (a.rewards(), b.rewards())
        XCTAssertEqual(ra, rb)
        let (ua, ub) = try await (a.invites(), b.invites())
        XCTAssertEqual(ua, ub)
    }

    func testProgress() {
        func s(_ q: Int, _ n: Int) -> RewardsSummary { RewardsSummary(balance: .eur(0), earned: [], qualifiedInvites: q, invitesForNextReward: n, redeemSteps: []) }
        XCTAssertEqual(RewardsPresentation.progress(s(1, 4)), 0.25)
        XCTAssertEqual(RewardsPresentation.progress(s(5, 4)), 1)
        XCTAssertEqual(RewardsPresentation.progress(s(1, 0)), 0)
        XCTAssertEqual(RewardsPresentation.remaining(s(1, 4)), 3)
        XCTAssertEqual(RewardsPresentation.remaining(s(5, 4)), 0)
    }

    func testInviteStateMapping() {
        XCTAssertEqual(InviteState.allCases.count, 3)
        for state in InviteState.allCases { _ = RewardsPresentation.statusText(state) }
    }

    func testFlagOffHidesEntries() {
        XCTAssertFalse(RewardsPresentation.showsEntries(FeatureFlags(arguments: ["-FLAG_OFF", "referral"])))
        XCTAssertTrue(RewardsPresentation.showsEntries(.allOn))
    }

    func testViewModelLoads() async {
        let model = RewardsViewModel(client: StubGrowthClient(latency: .zero))
        await model.load()
        XCTAssertEqual(model.phase, .loaded)
        XCTAssertEqual(model.invites.count, 3)
        XCTAssertNotNil(model.rules)
    }

    func testSnapshots() async {
        let recording = ProcessInfo.processInfo.environment["SNAPSHOT_RECORD"] == "1"
        let model = RewardsViewModel(client: StubGrowthClient(latency: .zero))
        await model.load()
        let size = CGSize(width: 393, height: 852)
        withSnapshotTesting(record: recording ? .all : .missing) {
            for language in AppLanguage.allCases {
                for (name, view) in [("invite", AnyView(InviteFriendsView(model: model, campaign: nil))), ("rewards", AnyView(RewardsView(model: model)))] {
                    let v = view.environment(\.locale, Locale(identifier: language.localeIdentifier)).frame(width: size.width, height: size.height)
                    assertSnapshot(of: UIHostingController(rootView: v),
                                   as: .image(on: .init(safeArea: .init(top: 47, left: 0, bottom: 34, right: 0), size: size, traits: .init(userInterfaceStyle: .light)), precision: 1, perceptualPrecision: 0.98),
                                   named: "\(name)-\(language.localeIdentifier)")
                }
            }
        }
    }
}
