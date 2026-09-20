import SwiftUI

/// Full-width pill call to action. `.primary` is ink on the page,
/// `.secondary` is a quiet gray pill, `.onDark` is white for hero screens.
public struct PrimaryButton: View {
    public enum Style { case primary, secondary, onDark, heroSecondary, outlineOnDark }

    private let title: LocalizedStringKey
    private let style: Style
    private let icon: PhIcon?
    private let systemImage: String?
    private let isLoading: Bool
    private let action: () -> Void
    @Environment(\.isEnabled) private var isEnabled

    public init(_ title: LocalizedStringKey, style: Style = .primary, icon: PhIcon? = nil, systemImage: String? = nil, isLoading: Bool = false, action: @escaping () -> Void) {
        self.title = title
        self.style = style
        self.icon = icon
        self.systemImage = systemImage
        self.isLoading = isLoading
        self.action = action
    }

    public var body: some View {
        Button(action: action) {
            ZStack {
                HStack(spacing: BSpacing.xs) {
                    if let icon { Ph(icon, .fill, size: 20) }
                    // SF Symbols only where Apple requires its own artwork (the Apple logo).
                    if let systemImage { Image(systemName: systemImage).font(.system(size: 18, weight: .semibold)) }
                    Text(title).bFont(.headline)
                }
                .opacity(isLoading ? 0 : 1)
                if isLoading { ProgressView().tint(foreground) }
            }
            .frame(maxWidth: .infinity, minHeight: BSize.button)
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
        case .heroSecondary, .outlineOnDark: BColor.onHero
        }
    }

    private var background: Color {
        switch style {
        case .primary: BColor.ink
        case .secondary: BColor.surface
        case .onDark: BColor.onHero
        case .heroSecondary: BColor.heroSurface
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
