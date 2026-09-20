import Foundation

/// A calling-code choice for the phone step. Ethiopia plus the main
/// European countries the diaspora sends from.
struct Country: Identifiable, Equatable, Hashable {
    let regionCode: String
    let dialCode: String
    let nameKey: String

    var id: String { regionCode }

    var localizedName: String { Locale.current.localizedString(forRegionCode: regionCode) ?? regionCode }

    static let all: [Country] = [
        ("NL", "31"), ("DE", "49"), ("FR", "33"), ("BE", "32"), ("IT", "39"), ("ES", "34"),
        ("SE", "46"), ("NO", "47"), ("DK", "45"), ("FI", "358"), ("GB", "44"), ("IE", "353"),
        ("CH", "41"), ("AT", "43"), ("ET", "251"),
    ].map { Country(regionCode: $0.0, dialCode: $0.1, nameKey: $0.0) }

    /// The device's region if we support it, otherwise the Netherlands.
    static var deviceDefault: Country {
        // Senders live in Europe; Ethiopia stays selectable but is never the default.
        let region = Locale.current.region?.identifier
        return all.first { $0.regionCode == region && $0.regionCode != "ET" } ?? all[0]
    }
}
