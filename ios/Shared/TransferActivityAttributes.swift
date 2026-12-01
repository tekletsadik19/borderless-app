import ActivityKit
import Foundation

/// What the lock screen and Dynamic Island show for a transfer in flight.
/// Compiled into both the app and the widget extension, so it carries only
/// plain values: no amounts (visible on a locked phone) and no package types.
struct TransferActivityAttributes: ActivityAttributes {
    struct ContentState: Codable, Hashable {
        enum Phase: String, Codable, Hashable { case inProgress, delivered, stopped }

        /// 0 safety check, 1 collecting, 2 sending, 3 delivered.
        var stage: Int
        var phase: Phase
        /// Already localized by the app, so the extension needs no string catalog.
        var headline: String
        /// Whether the money can still be stopped: shows the Cancel button.
        var canCancel: Bool = false
        /// Button titles, localized by the app for the same reason as `headline`.
        var cancelLabel: String = "Cancel"
        var receiptLabel: String = "View receipt"
    }

    static let stageCount = 4

    let transferID: String
    /// First name only: it shows on a locked screen.
    let recipientFirstName: String
}
