import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// A titled card of rows, the way Wise and Revolut group settings.
struct SettingsGroup<Content: View>: View {
    let title: LocalizedStringKey
    @ViewBuilder let content: Content

    var body: some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Text(title).bFont(.callout, weight: .semibold).foregroundStyle(BColor.textSecondary)
                .padding(.leading, BSpacing.xs)
                .accessibilityAddTraits(.isHeader)
            VStack(spacing: 0) { content }
                .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
        }
    }
}

/// Icon in a soft circle, the same for every row so the list scans quickly.
private struct RowIcon: View {
    let icon: PhIcon
    var tint: Color = BColor.accent

    var body: some View {
        Ph(icon, .regular, size: 20).foregroundStyle(tint)
            .frame(width: 36, height: 36)
            .background(BColor.background, in: Circle())
            .accessibilityHidden(true)
    }
}

private struct RowDivider: View {
    var body: some View {
        Rectangle().fill(BColor.separator).frame(height: 1).padding(.leading, 60)
    }
}

/// A tappable row: icon, title, an optional value on the right, a chevron.
struct SettingsRow: View {
    let icon: PhIcon
    let title: LocalizedStringKey
    var detail: String?
    var badge: LocalizedStringKey?
    var tint: Color = BColor.accent
    var isLast = false
    /// False for a row that only reports state (nothing opens).
    var showsChevron = true
    let action: () -> Void

    var body: some View {
        VStack(spacing: 0) {
            Button(action: action) {
                HStack(spacing: BSpacing.sm) {
                    RowIcon(icon: icon, tint: tint)
                    Text(title).bFont(.body).foregroundStyle(BColor.textPrimary)
                    Spacer(minLength: BSpacing.xs)
                    if let badge {
                        Text(badge).bFont(.caption, weight: .semibold).foregroundStyle(BColor.textPrimary)
                            .padding(.horizontal, BSpacing.xs).padding(.vertical, 3)
                            .background(BColor.gold.opacity(0.3), in: Capsule())
                    }
                    if let detail {
                        Text(verbatim: detail).bFont(.callout).foregroundStyle(BColor.textSecondary).lineLimit(1)
                    }
                    if showsChevron { Ph(.caretRight, .bold, size: 12).foregroundStyle(BColor.textSecondary.opacity(0.6)) }
                }
                .padding(.horizontal, BSpacing.sm)
                .frame(minHeight: BSize.row)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityElement(children: .combine)
            if !isLast { RowDivider() }
        }
    }
}

/// A row with a switch. The subtitle says what turning it on does.
struct SettingsToggleRow: View {
    let icon: PhIcon
    let title: LocalizedStringKey
    var subtitle: LocalizedStringKey?
    var tint: Color = BColor.accent
    var isLast = false
    @Binding var isOn: Bool

    var body: some View {
        VStack(spacing: 0) {
            Toggle(isOn: $isOn) {
                HStack(spacing: BSpacing.sm) {
                    RowIcon(icon: icon, tint: tint)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(title).bFont(.body).foregroundStyle(BColor.textPrimary)
                        if let subtitle {
                            Text(subtitle).bFont(.caption).foregroundStyle(BColor.textSecondary)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                    }
                }
            }
            .tint(BColor.accent)
            .padding(.horizontal, BSpacing.sm)
            .padding(.vertical, BSpacing.xs)
            .frame(minHeight: BSize.row)
            if !isLast { RowDivider() }
        }
    }
}

/// Who is signed in, and whether they can send yet. Verification is the
/// state that decides what the rest of the app allows, so it sits here.
struct ProfileHeader: View {
    let name: String
    var hasName = true
    let phone: String?
    let verification: VerificationStatus
    let onVerify: () -> Void

    var body: some View {
        VStack(spacing: BSpacing.sm) {
            HStack(spacing: BSpacing.sm) {
                Group {
                    if let initials { Text(verbatim: initials).bFont(.title) } else { Ph(.user, .fill, size: 28) }
                }
                .foregroundStyle(BColor.onInk)
                .frame(width: 64, height: 64).background(BColor.ink, in: Circle())
                VStack(alignment: .leading, spacing: BSpacing.xxs) {
                    Text(verbatim: name).bFont(.title).foregroundStyle(BColor.textPrimary).lineLimit(1).minimumScaleFactor(0.7)
                    if let phone { Text(verbatim: phone).bFont(.callout).foregroundStyle(BColor.textSecondary) }
                }
                Spacer(minLength: 0)
            }
            // One element, read as the name and number: the initials are a picture of
            // the name, not something to read out a second time.
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text(verbatim: [name, phone].compactMap { $0 }.joined(separator: ", ")))
            statusRow
        }
    }

    /// Nil until the account has a name, so the avatar shows a person, not "YA".
    var initials: String? {
        guard hasName else { return nil }
        let letters = name.split(separator: " ").prefix(2).compactMap(\.first).map(String.init).joined().uppercased()
        return letters.isEmpty ? nil : letters
    }

    @ViewBuilder private var statusRow: some View {
        switch verification {
        case .verified:
            status(icon: .shieldCheck, fill: true, title: "Identity verified", detail: "You're all set to send.", tint: BColor.success, action: onVerify)
        case .pending:
            status(icon: .clock, fill: true, title: "Verification in review", detail: "Usually up to a day. We'll notify you.", tint: BColor.textPrimary, action: onVerify)
        case .notStarted:
            status(icon: .identificationCard, fill: false, title: "Verify your identity", detail: "Needed before your first transfer.", tint: BColor.ink, action: onVerify)
        }
    }

    private func status(icon: PhIcon, fill: Bool, title: LocalizedStringKey, detail: LocalizedStringKey, tint: Color, action: (() -> Void)?) -> some View {
        let content = HStack(spacing: BSpacing.sm) {
            Ph(icon, fill ? .fill : .regular, size: 22).foregroundStyle(tint).frame(width: 36)
            VStack(alignment: .leading, spacing: 2) {
                Text(title).bFont(.headline).foregroundStyle(BColor.textPrimary)
                Text(detail).bFont(.caption).foregroundStyle(BColor.textSecondary)
            }
            Spacer(minLength: 0)
            if action != nil { Ph(.caretRight, .bold, size: 12).foregroundStyle(BColor.textSecondary) }
        }
        .padding(BSpacing.sm)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
        return Group {
            if let action { Button(action: action) { content }.buttonStyle(.plain) } else { content }
        }
        .accessibilityElement(children: .combine)
    }
}

/// Where this build stands, from the briefing: demo builds are visibly
/// labelled and cannot move real money.
struct BuildInfo {
    static var version: String { Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "1.0" }
    static var build: String { Bundle.main.infoDictionary?["CFBundleVersion"] as? String ?? "1" }
    /// Every partner is still a simulator, so no build can move real money.
    static let isSimulated = true
}
