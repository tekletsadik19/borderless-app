import Foundation

/// The closed set of languages the product ships in. Raw values match
/// `borderless.common.v1.Language` on the wire.
public enum AppLanguage: Int32, CaseIterable, Sendable, Identifiable {
    case english = 1
    case amharic = 2
    case afaanOromo = 3
    case tigrinya = 4

    public var id: Int32 { rawValue }

    /// BCP 47 code used to select the string catalog localization.
    public var localeIdentifier: String {
        switch self {
        case .english: "en"
        case .amharic: "am"
        case .afaanOromo: "om"
        case .tigrinya: "ti"
        }
    }
}

public extension AppLanguage {
    /// The first of the user's preferred languages we ship, else English.
    static var deviceDefault: AppLanguage {
        for identifier in Locale.preferredLanguages {
            let code = Locale(identifier: identifier).language.languageCode?.identifier
            if let match = allCases.first(where: { $0.localeIdentifier == code }) { return match }
        }
        return .english
    }
}
