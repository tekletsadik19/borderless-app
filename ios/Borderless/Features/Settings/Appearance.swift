import BorderlessUI
import SwiftUI

/// Light, dark, or whatever the phone is set to. Stored on the device.
enum AppearancePreference: String, CaseIterable, Identifiable {
    case system, light, dark

    static let storageKey = "pref.appearance"
    var id: String { rawValue }

    var colorScheme: ColorScheme? {
        switch self {
        case .system: nil
        case .light: .light
        case .dark: .dark
        }
    }

    var title: LocalizedStringKey {
        switch self {
        case .system: "System"
        case .light: "Light"
        case .dark: "Dark"
        }
    }

    var icon: PhIcon {
        switch self {
        case .system: .gear
        case .light: .sun
        case .dark: .moon
        }
    }
}

/// Applies the saved appearance to everything beneath it, sheets included.
struct AppearanceApplier: ViewModifier {
    @AppStorage(AppearancePreference.storageKey) private var raw = AppearancePreference.system.rawValue

    func body(content: Content) -> some View {
        content.preferredColorScheme((AppearancePreference(rawValue: raw) ?? .system).colorScheme)
    }
}

/// A settings row whose value is picked from a menu.
struct AppearanceRow: View {
    @AppStorage(AppearancePreference.storageKey) private var raw = AppearancePreference.system.rawValue
    var isLast = false

    private var current: AppearancePreference { AppearancePreference(rawValue: raw) ?? .system }

    var body: some View {
        Menu {
            ForEach(AppearancePreference.allCases) { option in
                Button { raw = option.rawValue } label: {
                    if option == current { Label { Text(option.title) } icon: { Image(systemName: "checkmark") } } else { Text(option.title) }
                }
            }
        } label: {
            HStack(spacing: BSpacing.sm) {
                Ph(current == .system ? .moon : current.icon, .regular, size: 20).foregroundStyle(BColor.accent)
                    .frame(width: 36, height: 36).background(BColor.background, in: Circle())
                Text("Appearance").bFont(.body).foregroundStyle(BColor.textPrimary)
                Spacer(minLength: BSpacing.xs)
                Text(current.title).bFont(.callout).foregroundStyle(BColor.textSecondary)
                Ph(.caretDown, .bold, size: 12).foregroundStyle(BColor.textSecondary.opacity(0.6))
            }
            .padding(.horizontal, BSpacing.sm)
            .frame(minHeight: BSize.row)
            .contentShape(Rectangle())
        }
        .accessibilityLabel(Text("Appearance"))
        .accessibilityValue(Text(current.title))
        if !isLast { Rectangle().fill(BColor.separator).frame(height: 1).padding(.leading, 60) }
    }
}
