import BorderlessUI
import SwiftUI

/// The frame every "more ways to send" page shares, so Pay a bill, Family pot,
/// Recurring, Rate alerts, Split and Card all sit the same way: a back or close
/// button, a large title, content that scrolls, and the one action pinned to the
/// bottom. Presented full screen, never as a sheet.
struct ServicePage<Content: View, Footer: View>: View {
    let title: LocalizedStringKey
    var subtitle: LocalizedStringKey?
    /// `.x` closes the whole page; `.caretLeft` steps back inside it.
    var backIcon: PhIcon = .x
    let onBack: () -> Void
    @ViewBuilder let content: () -> Content
    @ViewBuilder let footer: () -> Footer

    private var hasFooter: Bool { Footer.self != EmptyView.self }

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Button(action: onBack) {
                    Ph(backIcon, .bold, size: 20).foregroundStyle(BColor.textPrimary)
                        .frame(width: 44, height: 44).contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(Text(backIcon == .x ? "Close" : "Back"))
                .padding(.leading, ScreenScaffold<EmptyView, EmptyView>.horizontalMargin - 16)
                Spacer()
            }
            .frame(height: BSize.topBar)

            ScrollView {
                VStack(alignment: .leading, spacing: BSpacing.lg) {
                    ScreenHeading(title, subtitle: subtitle)
                    content()
                }
                .padding(.horizontal, ScreenScaffold<EmptyView, EmptyView>.horizontalMargin)
                .padding(.top, BSpacing.xs)
                .padding(.bottom, BSpacing.lg)
            }
            .scrollIndicators(.hidden)
            .scrollDismissesKeyboard(.interactively)

            if hasFooter {
                footer()
                    .padding(.horizontal, ScreenScaffold<EmptyView, EmptyView>.horizontalMargin)
                    .padding(.top, BSpacing.sm)
                    .padding(.bottom, BSpacing.md)
                    .frame(maxWidth: .infinity)
                    .background(BColor.background)
            }
        }
        .background(BColor.background.ignoresSafeArea())
    }
}

extension ServicePage where Footer == EmptyView {
    init(title: LocalizedStringKey, subtitle: LocalizedStringKey? = nil, backIcon: PhIcon = .x, onBack: @escaping () -> Void, @ViewBuilder content: @escaping () -> Content) {
        self.init(title: title, subtitle: subtitle, backIcon: backIcon, onBack: onBack, content: content, footer: { EmptyView() })
    }
}

// MARK: - Shared pieces

/// A labelled text field in the app's input style.
struct ServiceField<Trailing: View>: View {
    let title: LocalizedStringKey
    let prompt: LocalizedStringKey
    @Binding var text: String
    var keyboard: UIKeyboardType = .default
    var monospaced = false
    @ViewBuilder var trailing: () -> Trailing

    var body: some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Text(title).bFont(.callout).foregroundStyle(BColor.textSecondary)
            HStack(spacing: BSpacing.xs) {
                TextField(prompt, text: $text).keyboardType(keyboard).bFont(.body).monospacedDigit(monospaced)
                trailing()
            }
            .padding(.horizontal, BSpacing.md)
            .frame(height: BSize.field)
            .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
        }
    }
}

extension ServiceField where Trailing == EmptyView {
    init(title: LocalizedStringKey, prompt: LocalizedStringKey, text: Binding<String>, keyboard: UIKeyboardType = .default, monospaced: Bool = false) {
        self.init(title: title, prompt: prompt, text: text, keyboard: keyboard, monospaced: monospaced, trailing: { EmptyView() })
    }
}

private extension View {
    @ViewBuilder func monospacedDigit(_ on: Bool) -> some View { if on { monospacedDigit() } else { self } }
}

/// The big number a page is about: a light prefix, then the figure, editable.
struct ServiceAmountField: View {
    let prefix: String
    let prompt: String
    @Binding var text: String
    var maxDigits = 5
    @FocusState private var focused: Bool

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 6) {
            Text(verbatim: prefix).bFont(.title, weight: .regular)
                .foregroundStyle(text.isEmpty ? BColor.textSecondary.opacity(0.4) : BColor.textSecondary)
            TextField(prompt, text: $text)
                .keyboardType(.numberPad).focused($focused)
                .bFont(.display).monospacedDigit().minimumScaleFactor(0.5).lineLimit(1)
                .onChange(of: text) { _, new in text = String(new.filter(\.isNumber).prefix(maxDigits)) }
        }
        .contentShape(Rectangle())
        .onTapGesture { focused = true }
    }
}

/// A selectable capsule, ink when chosen.
struct ServiceChip: View {
    let title: LocalizedStringKey
    let selected: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text(title).bFont(.callout, weight: .semibold)
                .foregroundStyle(selected ? BColor.onInk : BColor.textPrimary)
                .lineLimit(1)
                .padding(.horizontal, BSpacing.md).frame(minHeight: 40)
                .background(selected ? BColor.ink : BColor.surface, in: Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}

/// Initials in a tinted tile: a person or a biller at a glance.
struct ServiceTile: View {
    let text: String
    var size: CGFloat = 44
    var round = true

    var body: some View {
        Text(verbatim: text).bFont(size > 40 ? .headline : .callout, weight: .semibold).foregroundStyle(BColor.accent)
            .frame(width: size, height: size)
            .background(BColor.accent.opacity(0.12), in: round ? AnyShape(Circle()) : AnyShape(RoundedRectangle(cornerRadius: 12)))
            .accessibilityHidden(true)
    }
}

/// Rows in one rounded group with hairlines between them.
struct ServiceGroup<Content: View>: View {
    var inset: CGFloat = 68
    @ViewBuilder let content: () -> Content

    var body: some View {
        VStack(spacing: 0) { content() }
            .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
    }
}

struct ServiceDivider: View {
    var inset: CGFloat = 68
    var body: some View { Rectangle().fill(BColor.separator).frame(height: 1).padding(.leading, inset) }
}

/// A calm note in place of an empty list.
struct ServiceEmpty: View {
    let icon: PhIcon
    let title: LocalizedStringKey
    let message: LocalizedStringKey

    var body: some View {
        VStack(spacing: BSpacing.sm) {
            Ph(icon, .regular, size: 28).foregroundStyle(BColor.accent)
                .frame(width: 64, height: 64).background(BColor.accent.opacity(0.1), in: Circle())
                .accessibilityHidden(true)
            Text(title).bFont(.headline).foregroundStyle(BColor.textPrimary)
            Text(message).bFont(.callout).foregroundStyle(BColor.textSecondary).multilineTextAlignment(.center)
        }
        .frame(maxWidth: .infinity)
        .padding(.vertical, BSpacing.xl)
        .padding(.horizontal, BSpacing.md)
    }
}
