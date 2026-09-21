import BorderlessNetworking
import XCTest
@testable import Borderless

final class NotificationTests: XCTestCase {
    private func defaults() -> UserDefaults {
        let suite = UserDefaults(suiteName: "notif-\(UUID().uuidString)")!
        return suite
    }

    func testDefaultsAndSwitches() {
        let store = defaults()
        let prefs = NotificationPreferences(defaults: store)
        XCTAssertTrue(prefs.allows(.transferUpdates))
        XCTAssertFalse(prefs.allows(.offers))
        store.set(false, forKey: "pref.transferUpdates")
        XCTAssertFalse(prefs.allows(.transferUpdates))
    }

    func testSecurityAlertsCannotBeTurnedOff() {
        let store = defaults()
        store.set(false, forKey: "pref.securityAlerts")
        XCTAssertTrue(NotificationPreferences(defaults: store).allows(.securityAlerts))
        XCTAssertFalse(NotificationCategory.securityAlerts.isUserControllable)
    }

    func testRouteRoundTrips() {
        for route in [NotificationRoute.transfer(id: "t1"), .security, .rates] {
            XCTAssertEqual(NotificationRoute(userInfo: route.userInfo), route)
        }
        XCTAssertNil(NotificationRoute(userInfo: ["route": "transfer"]))
        XCTAssertNil(NotificationRoute(userInfo: ["route": "nope"]))
    }

    func testOnlyMeaningfulStatesNotify() {
        let base = StubTransfersClient.demoHistory(recipients: StubRecipientsClient.demoRecipients)
        guard let first = base.first else { return XCTFail("no demo history") }
        var transfer = first.with(status: .payoutPending)
        XCTAssertNil(TransferNotification.make(for: transfer))
        transfer = first.with(status: .completed)
        let note = TransferNotification.make(for: transfer)
        XCTAssertEqual(note?.category, .transferUpdates)
        XCTAssertEqual(note?.route, .transfer(id: transfer.id))
    }
}
