import BorderlessUI
import SwiftUI

/// One layout for the two permission asks (Face ID, notifications): an
/// icon, a reason, a primary action and a quiet "Not now".
struct OptInView: View {
    let icon: PhIcon
    let title: LocalizedStringKey
    let subtitle: LocalizedStringKey
    let primary: LocalizedStringKey
    let isLoading: Bool
    let onPrimary: () -> Void
    let onSkip: () -> Void

    var body: some View {
        ScreenScaffold(title: title, subtitle: subtitle) {
            Circle()
                .fill(BColor.surface)
                .frame(width: 148, height: 148)
                .overlay(Ph(icon, .regular, size: 64).foregroundStyle(BColor.ink))
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .accessibilityHidden(true)
        } footer: {
            VStack(spacing: BSpacing.xs) {
                PrimaryButton(primary, isLoading: isLoading, action: onPrimary)
                PrimaryButton("Not now", style: .secondary, action: onSkip)
                    .disabled(isLoading)
            }
        }
    }
}
