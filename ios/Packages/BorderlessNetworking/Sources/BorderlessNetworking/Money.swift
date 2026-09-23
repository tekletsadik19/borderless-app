import Foundation

/// An amount in minor units (cents), never a floating point number.
/// Mirrors `borderless.common.v1.Money`.
public struct Money: Equatable, Hashable, Sendable, Codable {
    public let minorUnits: Int64
    public let currency: String

    public init(minorUnits: Int64, currency: String) {
        self.minorUnits = minorUnits
        self.currency = currency
    }

    public static func eur(_ minorUnits: Int64) -> Money { Money(minorUnits: minorUnits, currency: "EUR") }
    public static func etb(_ minorUnits: Int64) -> Money { Money(minorUnits: minorUnits, currency: "ETB") }

    /// Whole-unit value for display only. Never do arithmetic on this.
    public var majorUnits: Decimal { Decimal(minorUnits) / 100 }
}
