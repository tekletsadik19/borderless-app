import CoreText
import SwiftUI

/// Registers the bundled Noto Sans Ethiopic weights once. Without it iOS
/// falls back to Kefa, a serif face that clashes with the Latin sans.
enum BorderlessFonts {
    static let registered: Bool = {
        for weight in ["Regular", "Medium", "SemiBold", "Bold"] {
            guard let url = Bundle.module.url(forResource: "NotoSansEthiopic-\(weight)", withExtension: "ttf", subdirectory: "Fonts")
                ?? Bundle.module.url(forResource: "NotoSansEthiopic-\(weight)", withExtension: "ttf")
            else { continue }
            CTFontManagerRegisterFontsForURL(url as CFURL, .process, nil)
        }
        return true
    }()
}

/// Applies a typography token, scales with Dynamic Type, and switches to
/// Noto Sans Ethiopic for Amharic and Tigrinya so both scripts share one
/// sans-serif voice. Ge'ez runs 20-40% wider and taller than Latin, so
/// text should wrap rather than truncate.
public struct BFont: ViewModifier {
    public enum Style { case display, largeTitle, title, headline, body, callout, caption, keypad }

    private let style: Style
    @ScaledMetric private var size: CGFloat
    @Environment(\.locale) private var locale

    public init(_ style: Style) {
        self.style = style
        _size = ScaledMetric(wrappedValue: Self.token(style).size)
    }

    public func body(content: Content) -> some View {
        let token = Self.token(style)
        let usesEthiopic = ["am", "ti"].contains(locale.language.languageCode?.identifier ?? "")
        return content
            .font(usesEthiopic ? Self.ethiopic(size: size, weight: token.weight) : .system(size: size, weight: token.weight))
            .lineSpacing(usesEthiopic ? size * 0.12 : 0)
    }

    private static func ethiopic(size: CGFloat, weight: Font.Weight) -> Font {
        _ = BorderlessFonts.registered
        let name: String
        switch weight {
        case .bold, .heavy, .black: name = "NotoSansEthiopic-Bold"
        case .semibold: name = "NotoSansEthiopic-SemiBold"
        case .medium: name = "NotoSansEthiopic-Medium"
        default: name = "NotoSansEthiopic-Regular"
        }
        return .custom(name, fixedSize: size)
    }

    private static func token(_ style: Style) -> (size: CGFloat, weight: Font.Weight) {
        switch style {
        case .display: BTypography.display
        case .largeTitle: BTypography.largeTitle
        case .title: BTypography.title
        case .headline: BTypography.headline
        case .body: BTypography.body
        case .callout: BTypography.callout
        case .caption: BTypography.caption
        case .keypad: BTypography.keypad
        }
    }
}

public extension View {
    func bFont(_ style: BFont.Style) -> some View { modifier(BFont(style)) }
}
