import SwiftUI

/// Title and optional subtitle, exactly as `ScreenScaffold` draws them.
/// Exposed so a screen that must scroll as a whole (a long form) can put
/// the heading inside its scroll view and keep the same look.
public struct ScreenHeading: View {
    private let title: LocalizedStringKey
    private let subtitle: LocalizedStringKey?

    public init(_ title: LocalizedStringKey, subtitle: LocalizedStringKey? = nil) {
        self.title = title
        self.subtitle = subtitle
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Text(title).bFont(.largeTitle).foregroundStyle(BColor.textPrimary)
            if let subtitle {
                Text(subtitle).bFont(.body).foregroundStyle(BColor.textSecondary)
            }
        }
        .fixedSize(horizontal: false, vertical: true)
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityAddTraits(.isHeader)
    }
}

/// The one layout every full screen uses, so titles, margins and the
/// bottom action sit in exactly the same place from screen to screen.
///
///   top bar (fixed 52pt)  ->  heading  ->  content  ->  footer pinned to
///   the bottom safe area (it rides above the keyboard automatically).
public struct ScreenScaffold<Content: View, Footer: View>: View {
    public static var horizontalMargin: CGFloat { BSpacing.lg }
    /// Widest the content column grows. A folded phone is narrower than this,
    /// so nothing changes there; an unfolded inner screen or landscape keeps a
    /// readable column centred instead of stretching edge to edge.
    public static var maxContentWidth: CGFloat { 560 }

    private let title: LocalizedStringKey?
    private let subtitle: LocalizedStringKey?
    private let content: Content
    private let footer: Footer

    public init(
        title: LocalizedStringKey?,
        subtitle: LocalizedStringKey? = nil,
        @ViewBuilder content: () -> Content,
        @ViewBuilder footer: () -> Footer
    ) {
        self.title = title
        self.subtitle = subtitle
        self.content = content()
        self.footer = footer()
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: BSpacing.lg) {
            if let title { ScreenHeading(title, subtitle: subtitle) }

            content
                .frame(maxWidth: .infinity, alignment: .leading)
        }
        .padding(.horizontal, Self.horizontalMargin)
        .padding(.top, BSpacing.xs)
        .frame(maxWidth: Self.maxContentWidth + 2 * Self.horizontalMargin, maxHeight: .infinity, alignment: .top)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        .safeAreaInset(edge: .bottom, spacing: 0) {
            footer
                .padding(.horizontal, Self.horizontalMargin)
                .padding(.top, BSpacing.sm)
                .padding(.bottom, BSpacing.md)
                .frame(maxWidth: Self.maxContentWidth + 2 * Self.horizontalMargin)
                .frame(maxWidth: .infinity)
                .background(BColor.background)
        }
        .background(BColor.background.ignoresSafeArea())
    }
}

public extension ScreenScaffold {
    /// A screen with no heading block (the content is the headline).
    init(@ViewBuilder content: () -> Content, @ViewBuilder footer: () -> Footer) {
        self.init(title: nil, subtitle: nil, content: content, footer: footer)
    }
}

public extension ScreenScaffold where Footer == EmptyView {
    init(title: LocalizedStringKey, subtitle: LocalizedStringKey? = nil, @ViewBuilder content: () -> Content) {
        self.init(title: title, subtitle: subtitle, content: content, footer: { EmptyView() })
    }
}
