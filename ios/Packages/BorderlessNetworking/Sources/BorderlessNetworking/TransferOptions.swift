import Foundation

/// Why the sender is sending. A regulatory question every licensed provider
/// asks; it also helps spot patterns that look like fraud.
public enum TransferPurpose: String, CaseIterable, Sendable, Identifiable, Codable {
    case family, education, medical, housing, gift, savings, business, other
    public var id: String { rawValue }
}

/// Where the money for a transfer comes from.
public enum PayInMethod: String, CaseIterable, Sendable, Identifiable {
    case wallet, bank, card
    public var id: String { rawValue }

    /// Only card carries a fee, added on top of the amount sent.
    public var feeRate: Double { self == .card ? TopUpMethod.cardFeeRate : 0 }

    public func fee(on amount: Money) -> Money {
        Money(minorUnits: Int64((Double(amount.minorUnits) * feeRate).rounded()), currency: amount.currency)
    }

    /// How long a refund typically takes to reach the sender, by where it goes back to.
    public var refundBusinessDays: ClosedRange<Int>? {
        switch self {
        case .wallet: nil
        case .card: 3...5
        case .bank: 1...3
        }
    }
}

public extension TransferStatus {
    /// Until payout starts the money can still be stopped and returned.
    var canCancel: Bool {
        switch self {
        case .quoteReserved, .complianceReview, .payInPending, .payInSettled: true
        default: false
        }
    }
}
