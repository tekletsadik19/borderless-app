import SwiftUI

/// The single full-width call to action on a screen: an ink pill, the
/// highest-contrast element so the next step is never ambiguous.
public struct PrimaryButton: View {
    private let title: LocalizedStringKey
    private let isLoading: Bool
    private let action: () -> Void
    @Environment(\.isEnabled) private var isEnabled

    public init(_ title: LocalizedStringKey, isLoading: Bool = false, action: @escaping () -> Void) {
        self.title = title
        self.isLoading = isLoading
        self.action = action
    }

    public var body: some View {
        Button(action: action) {
            ZStack {
                Text(title).bFont(.headline).opacity(isLoading ? 0 : 1)
                if isLoading { ProgressView().tint(BColor.onInk) }
            }
            .frame(maxWidth: .infinity, minHeight: 56)
            .padding(.horizontal, BSpacing.md)
            .foregroundStyle(BColor.onInk)
            .background(BColor.ink.opacity(isEnabled ? 1 : 0.18), in: Capsule())
        }
        .buttonStyle(PressScaleStyle())
        .disabled(isLoading)
        .accessibilityAddTraits(isLoading ? .updatesFrequently : [])
    }
}

/// Subtle press feedback shared by tappable controls.
struct PressScaleStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .scaleEffect(configuration.isPressed ? 0.97 : 1)
            .animation(.easeOut(duration: 0.12), value: configuration.isPressed)
    }
}
