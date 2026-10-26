import BorderlessNetworking

/// The four-step timeline shown by `TrackerView`, derived from a transfer's
/// status. Pure so the mapping can be tested without a view.
enum TrackerStage: Int, CaseIterable {
    case safety, collecting, sending, delivered
}

enum TrackerMark: Equatable {
    case done, active, pending, failed
}

enum TrackerTimeline {
    static func mark(_ stage: TrackerStage, for status: TransferStatus) -> TrackerMark {
        switch status {
        case .completed:
            return .done
        case .failed, .refunded:
            // The payout is what failed; the money had already been collected.
            if stage.rawValue < TrackerStage.sending.rawValue { return .done }
            return stage == .sending ? .failed : .pending
        case .cancelled:
            // We don't know which step the sender stopped at, so claiming any
            // step finished (or failed) would be wrong. A cancel is not an error.
            return .pending
        case .quoteReserved:
            return .pending
        case .complianceReview, .payInPending, .payInSettled, .payoutPending:
            let active = activeStage(for: status)
            if stage.rawValue < active.rawValue { return .done }
            return stage == active ? .active : .pending
        }
    }

    private static func activeStage(for status: TransferStatus) -> TrackerStage {
        switch status {
        case .complianceReview: .safety
        case .payInPending: .collecting
        default: .sending
        }
    }
}
