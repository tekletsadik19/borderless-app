import CoreText
import SwiftUI

/// Registers the bundled fonts once: Manrope for all Latin text (Amharic
/// and Tigrinya fall to Noto Sans Ethiopic for Ge'ez). Ge'ez has no
/// meaningful bold or italic, so its hierarchy comes from size and
/// spacing; headlines there use the Bold cut. Without these fonts iOS falls
/// back to Kefa, which clashes with the Latin type.
public enum BorderlessFonts {
    static let registered: Bool = {
        for name in ["NotoSansEthiopic-Regular", "NotoSansEthiopic-Medium", "NotoSansEthiopic-SemiBold", "NotoSansEthiopic-Bold", "Manrope-Regular", "Manrope-Medium", "Manrope-SemiBold", "Manrope-Bold", "Manrope-ExtraBold", "ManropeDisplay-SemiBold", "ManropeDisplay-Bold", "ManropeDisplay-ExtraBold"] {
            guard let url = Bundle.module.url(forResource: name, withExtension: "ttf", subdirectory: "Fonts")
                ?? Bundle.module.url(forResource: name, withExtension: "ttf")
            else { continue }
            CTFontManagerRegisterFontsForURL(url as CFURL, .process, nil)
        }
        return true
    }()

    /// Puts the UIKit-drawn labels SwiftUI can't font (the tab bar) in the
    /// same family. Ge'ez titles fall to Noto Sans Ethiopic through the
    /// cascade, not to Kefa.
    @MainActor
    public static func applyChrome() {
        guard registered else { return }
        let size: CGFloat = 11
        guard let latin = UIFont(name: "Manrope-SemiBold", size: size) else { return }
        let geez = UIFontDescriptor(name: "NotoSansEthiopic-SemiBold", size: size)
        let font = UIFont(descriptor: latin.fontDescriptor.addingAttributes([.cascadeList: [geez]]), size: size)
        UITabBarItem.appearance().setTitleTextAttributes([.font: font], for: .normal)
        UITabBarItem.appearance().setTitleTextAttributes([.font: font], for: .selected)
    }
}

/// Applies a typography token and scales with Dynamic Type. In Amharic and
/// Tigrinya, Ge'ez glyphs come from Noto Sans Ethiopic while Latin letters
/// and digits stay Manrope, so a name, an amount or a rate looks the same in
/// every language. Ge'ez runs 20-40% wider and taller than Latin, so text
/// should wrap rather than truncate.
///
/// One family, Manrope, carries every Latin screen: headlines and money in
/// its heavier cuts, chat bubbles, list rows, buttons and badges in the
/// lighter ones, so a screen reads as one voice rather than a headline face
/// bolted onto system text. The two faces below differ only in weight and
/// spacing. System chrome we don't draw (alerts, the keyboard) stays SF Pro.
public struct BFont: ViewModifier {
    public enum Style { case amount, hero, display, largeTitle, title, headline, body, callout, caption, keypad }

    private let style: Style
    /// `.custom(_:fixedSize:)` opts out of Dynamic Type *and* SwiftUI's usual
    /// `.fontWeight()` cascade, which is why that modifier silently did
    /// nothing when chained after `.bFont()` on a custom face. This takes
    /// the weight directly instead.
    private let weightOverride: Font.Weight?
    @ScaledMetric private var size: CGFloat
    @Environment(\.locale) private var locale

    public init(_ style: Style, weight: Font.Weight? = nil) {
        self.style = style
        self.weightOverride = weight
        _size = ScaledMetric(wrappedValue: Self.token(style).size)
    }

    public func body(content: Content) -> some View {
        let token = Self.token(style)
        let weight = weightOverride ?? token.weight
        let usesEthiopic = ["am", "ti"].contains(locale.language.languageCode?.identifier ?? "")
        // Only the number pad is capped: its digits sit in fixed-size cells.
        // Everything else scales fully, which Apple's Dynamic Type audit requires.
        let size = min(size, token.size * Self.maxScale(style))
        return content
            .font(Self.font(token, weight: weight, size: size, ethiopic: usesEthiopic))
            .lineSpacing(usesEthiopic ? size * 0.12 : 0)
            .tracking(!usesEthiopic && token.face == .display ? -size * 0.02 : 0)
    }

    /// How far past its base size a token may scale. `nil` is uncapped.
    private static func maxScale(_ style: Style) -> CGFloat {
        switch style {
        case .keypad: 1.15
        case .amount, .hero, .display, .largeTitle, .title, .headline, .body, .callout, .caption: .infinity
        }
    }

    private static func font(_ token: (size: CGFloat, weight: Font.Weight, face: BFace), weight: Font.Weight, size: CGFloat, ethiopic: Bool) -> Font {
        _ = BorderlessFonts.registered
        let latin = token.face == .display ? Self.display(weight) : Self.manrope(weight)
        guard ethiopic else { return .custom(latin, fixedSize: size) }
        // Manrope first; only glyphs it lacks (Ge'ez) fall through to Noto.
        let geez = token.face == .display ? "NotoSansEthiopic-Bold" : Self.ethiopic(weight)
        guard let base = UIFont(name: latin, size: size) else { return .custom(geez, fixedSize: size) }
        let descriptor = base.fontDescriptor.addingAttributes([.cascadeList: [UIFontDescriptor(name: geez, size: size)]])
        return Font(UIFont(descriptor: descriptor, size: size) as CTFont)
    }

    /// Money gets the heaviest cut; a screen title one step down, so a
    /// balance figure still outweighs a heading around it, not the same
    /// loudness twice on one screen. These cuts carry a 1.2em line box (the
    /// body cuts keep Manrope's roomier 1.37em): SwiftUI ignores negative
    /// `lineSpacing`, so a wrapped headline can only be tightened in the font.
    static func display(_ weight: Font.Weight) -> String {
        switch weight {
        case .semibold: "ManropeDisplay-SemiBold"
        case .bold: "ManropeDisplay-Bold"
        default: "ManropeDisplay-ExtraBold"
        }
    }

    static func manrope(_ weight: Font.Weight) -> String {
        switch weight {
        case .heavy, .black: "Manrope-ExtraBold"
        case .bold: "Manrope-Bold"
        case .semibold: "Manrope-SemiBold"
        case .medium: "Manrope-Medium"
        default: "Manrope-Regular"
        }
    }

    private static func ethiopic(_ weight: Font.Weight) -> String {
        switch weight {
        case .bold, .heavy, .black: "NotoSansEthiopic-Bold"
        case .semibold: "NotoSansEthiopic-SemiBold"
        case .medium: "NotoSansEthiopic-Medium"
        default: "NotoSansEthiopic-Regular"
        }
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
    func bFont(_ style: BFont.Style, weight: Font.Weight? = nil) -> some View { modifier(BFont(style, weight: weight)) }
}
