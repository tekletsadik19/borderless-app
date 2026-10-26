import ActivityKit
import BorderlessNetworking
import Foundation

/// Keeps a Live Activity in step with a transfer: lock screen and Dynamic
/// Island show where the money is without opening the app. Started and updated
/// locally for now; `pushType` can move to `.token` once the backend sends
/// ActivityKit pushes.
struct TransferLiveActivityNotifier: TransferNotifier {
    func requestPermissionIfNeeded() async -> Bool { ActivityAuthorizationInfo().areActivitiesEnabled }

    func transferChanged(_ transfer: Transfer) async {
        guard ActivityAuthorizationInfo().areActivitiesEnabled else { return }
        let state = Self.contentState(for: transfer)
        let existing = Activity<TransferActivityAttributes>.activities.first { $0.attributes.transferID == transfer.id }

        guard let activity = existing else {
            guard !transfer.status.isTerminal else { return }
            let attributes = TransferActivityAttributes(transferID: transfer.id, recipientFirstName: Self.firstName(transfer.recipientName))
            _ = try? Activity.request(attributes: attributes, content: .init(state: state, staleDate: nil))
            return
        }
        let content = ActivityContent(state: state, staleDate: nil)
        if transfer.status.isTerminal {
            // Leave the result up for a few minutes, then let the system clear it.
            await activity.end(content, dismissalPolicy: .after(.now + 5 * 60))
        } else {
            await activity.update(content)
        }
    }

    static func contentState(for transfer: Transfer) -> TransferActivityAttributes.ContentState {
        var state = baseState(for: transfer)
        state.canCancel = transfer.status.canCancel
        state.cancelLabel = String(localized: "Cancel transfer")
        state.receiptLabel = String(localized: "View receipt")
        return state
    }

    private static func baseState(for transfer: Transfer) -> TransferActivityAttributes.ContentState {
        let name = transfer.recipientName
        switch transfer.status {
        case .completed:
            return .init(stage: TrackerStage.delivered.rawValue, phase: .delivered, headline: String(localized: "Delivered"))
        case .cancelled:
            return .init(stage: 0, phase: .stopped, headline: String(localized: "Transfer cancelled"))
        case .failed, .refunded:
            return .init(stage: TrackerStage.sending.rawValue, phase: .stopped, headline: String(localized: "Couldn't complete"))
        case .quoteReserved, .complianceReview:
            return .init(stage: TrackerStage.safety.rawValue, phase: .inProgress, headline: String(localized: "Safety check"))
        case .payInPending:
            return .init(stage: TrackerStage.collecting.rawValue, phase: .inProgress, headline: String(localized: "Collecting your payment"))
        case .payInSettled, .payoutPending:
            return .init(stage: TrackerStage.sending.rawValue, phase: .inProgress, headline: String(localized: "Sending to \(name)"))
        }
    }

    static func firstName(_ full: String) -> String {
        full.split(separator: " ").first.map(String.init) ?? full
    }
}

/// Fans one transfer change out to several notifiers (alerts, Live Activity).
struct CompositeTransferNotifier: TransferNotifier {
    let notifiers: [any TransferNotifier]

    func transferChanged(_ transfer: Transfer) async {
        for notifier in notifiers { await notifier.transferChanged(transfer) }
    }

    func requestPermissionIfNeeded() async -> Bool {
        var allowed = false
        for notifier in notifiers where await notifier.requestPermissionIfNeeded() { allowed = true }
        return allowed
    }
}
