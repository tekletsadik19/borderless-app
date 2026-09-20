import SwiftUI

/// Full-width pill call to action. `.primary` is ink on the page,
/// `.secondary` is a quiet gray pill, `.onDark` is white for hero screens.
public struct PrimaryButton: View {
    public enum Style { case primary, secondary, onDark, outlineOnDark }

    private let title: LocalizedStringKey
    private let style: Style
    private let isLoading: Bool
    private let action: () -> Void
    @Environment(\.isEnabled) private var isEnabled

    public init(_ title: LocalizedStringKey, style: Style = .primary, isLoading: Bool = false, action: @escaping () -> Void) {
        self.title = title
        self.style = style
        self.isLoading = isLoading
        self.action = action
    }

    public var body: some View {
        Button(action: action) {
            ZStack {
                Text(title).bFont(.headline).opacity(isLoading ? 0 : 1)
                if isLoading { ProgressView().tint(foreground) }
            }
            .frame(maxWidth: .infinity, minHeight: 56)
            .padding(.horizontal, BSpacing.md)
            .foregroundStyle(foreground)
            .background(background, in: Capsule())
            .overlay(Capsule().strokeBorder(border, lineWidth: 1.5))
            .opacity(isEnabled ? 1 : 0.35)
        }
        .buttonStyle(PressScaleStyle())
        .disabled(isLoading)
        .accessibilityAddTraits(isLoading ? .updatesFrequently : [])
    }

    private var foreground: Color {
        switch style {
        case .primary: BColor.onInk
        case .secondary: BColor.textPrimary
        case .onDark: BColor.hero
        case .outlineOnDark: BColor.onHero
        }
    }

    private var background: Color {
        switch style {
        case .primary: BColor.ink
        case .secondary: BColor.surface
        case .onDark: BColor.onHero
        case .outlineOnDark: .clear
        }
    }

    private var border: Color { style == .outlineOnDark ? BColor.onHeroSecondary.opacity(0.5) : .clear }
}

/// Subtle press feedback shared by tappable controls.
struct PressScaleStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .scaleEffect(configuration.isPressed ? 0.97 : 1)
            .animation(.easeOut(duration: 0.12), value: configuration.isPressed)
    }
}
