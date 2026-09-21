import BorderlessNetworking
import Foundation
import UserNotifications

/// Shows a notification for a transfer change. Behind a protocol so tests
/// never touch the system, and the real APNs path can replace it later.
protocol TransferNotifier: Sendable {
    func transferChanged(_ transfer: Transfer) async
    /// Asks for permission the first time it matters. Returns whether alerts are allowed.
    func requestPermissionIfNeeded() async -> Bool
}

struct NoopTransferNotifier: TransferNotifier {
    func transferChanged(_ transfer: Transfer) async {}
    func requestPermissionIfNeeded() async -> Bool { false }
}

/// Local stand-in for a push from the `notifications` service: it posts the
/// same payload shape, so tap handling is exercised end to end.
struct LocalTransferNotifier: TransferNotifier {
    var preferences = NotificationPreferences()
    var center: UNUserNotificationCenter { .current() }

    func requestPermissionIfNeeded() async -> Bool {
        let settings = await center.notificationSettings()
        switch settings.authorizationStatus {
        case .notDetermined: return (try? await center.requestAuthorization(options: [.alert, .badge, .sound])) ?? false
        case .denied: return false
        default: return true
        }
    }

    func transferChanged(_ transfer: Transfer) async {
        guard let note = TransferNotification.make(for: transfer), preferences.allows(note.category) else { return }
        let settings = await center.notificationSettings()
        guard settings.authorizationStatus == .authorized || settings.authorizationStatus == .provisional else { return }
        let content = UNMutableNotificationContent()
        content.title = note.title
        content.body = note.body
        content.sound = .default
        content.threadIdentifier = note.route.userInfo[NotificationRoute.idKey] ?? note.category.rawValue
        content.userInfo = note.route.userInfo
        // One notification per transfer and state, so a repeat replaces instead of stacking.
        let request = UNNotificationRequest(identifier: "\(transfer.id)-\(transfer.status)", content: content, trigger: nil)
        try? await center.add(request)
    }
}

/// Receives taps and decides whether to show a banner while the app is open.
final class NotificationRouter: NSObject, UNUserNotificationCenterDelegate, @unchecked Sendable {
    private let preferences: NotificationPreferences
    private let onRoute: @Sendable @MainActor (NotificationRoute) -> Void

    init(preferences: NotificationPreferences = NotificationPreferences(), onRoute: @escaping @Sendable @MainActor (NotificationRoute) -> Void) {
        self.preferences = preferences
        self.onRoute = onRoute
    }

    /// While the app is open the tracker already shows the change, so stay quiet.
    func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification) async -> UNNotificationPresentationOptions { [] }

    func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse) async {
        guard let route = NotificationRoute(userInfo: response.notification.request.content.userInfo) else { return }
        await onRoute(route)
    }
}
