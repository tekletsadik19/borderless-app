import BorderlessNetworking
import Foundation

/// The four kinds of push the backend `notifications` service sends (#25).
enum NotificationCategory: String, CaseIterable, Sendable {
    case transferUpdates, securityAlerts, rateAlerts, offers

    /// Security alerts protect the account, so there is no switch for them.
    var isUserControllable: Bool { self != .securityAlerts }

    var preferenceKey: String { "pref.\(rawValue)" }
    var defaultOn: Bool { self != .offers }
}

/// What the sender has switched on. Read fresh each time so a change in
/// Settings applies to the very next notification.
struct NotificationPreferences: Sendable {
    let defaults: UserDefaults

    init(defaults: UserDefaults = .standard) { self.defaults = defaults }

    func allows(_ category: NotificationCategory) -> Bool {
        guard category.isUserControllable else { return true }
        return defaults.object(forKey: category.preferenceKey) as? Bool ?? category.defaultOn
    }
}

/// Where tapping a notification goes. Carried in the payload's userInfo so a
/// push from the server and a local one behave the same.
enum NotificationRoute: Equatable, Sendable {
    case transfer(id: String)
    case security
    case rates

    static let routeKey = "route"
    static let idKey = "transferID"

    var userInfo: [String: String] {
        switch self {
        case .transfer(let id): [Self.routeKey: "transfer", Self.idKey: id]
        case .security: [Self.routeKey: "security"]
        case .rates: [Self.routeKey: "rates"]
        }
    }

    init?(userInfo: [AnyHashable: Any]) {
        switch userInfo[Self.routeKey] as? String {
        case "transfer":
            guard let id = userInfo[Self.idKey] as? String, !id.isEmpty else { return nil }
            self = .transfer(id: id)
        case "security": self = .security
        case "rates": self = .rates
        default: return nil
        }
    }
}

/// A notification ready to show: category (for the preference check), copy, route.
struct TransferNotification: Equatable, Sendable {
    let category: NotificationCategory
    let title: String
    let body: String
    let route: NotificationRoute

    /// Only states worth interrupting for. Nothing about a review says more than
    /// "we need one thing", never why (see ReviewPresentation).
    static func make(for transfer: Transfer, locale: Locale = .current) -> TransferNotification? {
        let name = transfer.recipientName
        let route = NotificationRoute.transfer(id: transfer.id)
        switch transfer.status {
        case .completed:
            return TransferNotification(
                category: .transferUpdates,
                title: String(localized: "Delivered", locale: locale),
                body: String(localized: "\(transfer.receive.formatted(in: locale)) has reached \(name).", locale: locale),
                route: route)
        case .refunded, .failed:
            return TransferNotification(
                category: .transferUpdates,
                title: String(localized: "Couldn't complete", locale: locale),
                body: String(localized: "Your transfer to \(name) didn't go through. Your money is coming back to you.", locale: locale),
                route: route)
        case .complianceReview where transfer.review?.needsSender == true:
            return TransferNotification(
                category: .transferUpdates,
                title: String(localized: "We need one thing from you", locale: locale),
                body: String(localized: "Your transfer to \(name) is on hold until you answer.", locale: locale),
                route: route)
        default:
            return nil
        }
    }
}
