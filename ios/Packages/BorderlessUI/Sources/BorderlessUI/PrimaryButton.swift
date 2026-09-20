import SwiftUI

/// The single full-width call to action on a screen.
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
                if isLoading { ProgressView().tint(BColor.onBrand) }
            }
            .frame(maxWidth: .infinity, minHeight: 52)
            .foregroundStyle(BColor.onBrand)
            .background(BColor.brand.opacity(isEnabled ? 1 : 0.4), in: RoundedRectangle(cornerRadius: BRadius.md))
        }
        .disabled(isLoading)
        .accessibilityAddTraits(isLoading ? .updatesFrequently : [])
    }
}
