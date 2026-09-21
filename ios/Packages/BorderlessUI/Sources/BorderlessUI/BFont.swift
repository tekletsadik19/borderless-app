import CoreText
import SwiftUI

/// Registers the bundled fonts once: Bricolage Grotesque ExtraBold for Latin
/// headlines and money amounts, Noto Sans Ethiopic for all Ge'ez text. Ge'ez
/// has no meaningful bold or italic, so its hierarchy comes from size and
/// spacing; headlines there use the Bold cut. Without these fonts iOS falls
/// back to Kefa, which clashes with the Latin type.
enum BorderlessFonts {
    static let registered: Bool = {
        for name in ["NotoSansEthiopic-Regular", "NotoSansEthiopic-Medium", "NotoSansEthiopic-SemiBold", "NotoSansEthiopic-Bold", "BricolageGrotesque-ExtraBold"] {
            guard let url = Bundle.module.url(forResource: name, withExtension: "ttf", subdirectory: "Fonts")
                ?? Bundle.module.url(forResource: name, withExtension: "ttf")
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
    public enum Style { case amount, hero, display, largeTitle, title, headline, body, callout, caption, keypad }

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
            .font(Self.font(token, size: size, ethiopic: usesEthiopic))
            .lineSpacing(usesEthiopic ? size * 0.12 : (token.face == .display ? -size * 0.08 : 0))
            .tracking(!usesEthiopic && token.face == .display ? -size * 0.02 : 0)
    }

    private static func font(_ token: (size: CGFloat, weight: Font.Weight, face: BFace), size: CGFloat, ethiopic: Bool) -> Font {
        _ = BorderlessFonts.registered
        switch (token.face, ethiopic) {
        case (.display, true): return .custom("NotoSansEthiopic-Bold", fixedSize: size)
        case (.display, false): return .custom("BricolageGrotesque-ExtraBold", fixedSize: size)
        case (.text, true): return Self.ethiopic(size: size, weight: token.weight)
        case (.text, false): return .system(size: size, weight: token.weight)
        }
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

    private static func token(_ style: Style) -> (size: CGFloat, weight: Font.Weight, face: BFace) {
        switch style {
        case .amount: BTypography.amount
        case .hero: BTypography.hero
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
