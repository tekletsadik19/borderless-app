import SwiftUI

/// Full-width pill call to action. `.primary` (signature green) is the one
/// main action on a screen; `.ink` is black/white (Sign in with Apple must
/// be); `.secondary` is a quiet warm pill; `.outline` a hairline pill.
public struct PrimaryButton: View {
    public enum Style { case primary, ink, secondary, outline }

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
            // Padding sits inside the frame so the fill and hairline share one shape.
            .padding(.horizontal, BSpacing.md)
            .frame(maxWidth: .infinity, minHeight: BSize.button)
            .foregroundStyle(isEnabled ? foreground : BColor.textSecondary.opacity(0.7))
            .background(isEnabled ? background : (style == .outline ? AnyShapeStyle(Color.clear) : AnyShapeStyle(BColor.separator)), in: Capsule())
            .overlay(Capsule().strokeBorder(border, lineWidth: 1.5))
            .opacity(isEnabled || style == .outline ? 1 : 1)
        }
        .buttonStyle(PressScaleStyle())
        .disabled(isLoading)
        .accessibilityAddTraits(isLoading ? .updatesFrequently : [])
    }

    private var foreground: Color {
        switch style {
        case .primary: BColor.onAccent
        case .ink: BColor.onInk
        case .secondary, .outline: BColor.textPrimary
        }
    }

    private var background: AnyShapeStyle {
        switch style {
        case .primary: AnyShapeStyle(BGradient.accent)
        case .ink: AnyShapeStyle(BColor.ink)
        case .secondary: AnyShapeStyle(BColor.surface)
        case .outline: AnyShapeStyle(Color.clear)
        }
    }

    private var border: Color { style == .outline ? BColor.separator : .clear }
}

/// Subtle press feedback shared by tappable controls.
struct PressScaleStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .scaleEffect(configuration.isPressed ? 0.97 : 1)
            .animation(.easeOut(duration: 0.12), value: configuration.isPressed)
    }
}
