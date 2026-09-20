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
