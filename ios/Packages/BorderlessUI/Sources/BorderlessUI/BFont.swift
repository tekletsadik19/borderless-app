import SwiftUI

/// Applies a typography token and scales it with Dynamic Type. Ge'ez
/// script (Amharic, Tigrinya) runs 20-40% wider than Latin, so text
/// should wrap rather than truncate: pair this with `.fixedSize(horizontal: false, vertical: true)`
/// where a line must show in full.
public struct BFont: ViewModifier {
    public enum Style { case display, largeTitle, title, headline, body, callout, caption, keypad }

    private let style: Style
    @ScaledMetric private var size: CGFloat

    public init(_ style: Style) {
        self.style = style
        _size = ScaledMetric(wrappedValue: Self.token(style).size)
    }

    public func body(content: Content) -> some View {
        content.font(.system(size: size, weight: Self.token(style).weight))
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
