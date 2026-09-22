import SwiftUI

/// A drag-to-reveal action, shown as the row is dragged past it (like Mail
/// or Contacts). Not `List.swipeActions`: this app's screens are plain
/// `ScrollView` + `VStack`, and `List` fights that layout (uneven row
/// insets even at zero), so this reimplements the gesture by hand.
public struct SwipeAction {
    public let title: LocalizedStringKey
    public let icon: PhIcon
    public let tint: Color
    public let action: () -> Void

    public init(title: LocalizedStringKey, icon: PhIcon, tint: Color, action: @escaping () -> Void) {
        self.title = title
        self.icon = icon
        self.tint = tint
        self.action = action
    }
}

/// Wraps any row content with a strip of actions revealed on each edge, one
/// button per action, each `width` wide. The content keeps its own layout
/// untouched; only an `offset` is applied.
public struct SwipeableRow<Content: View>: View {
    let leading: [SwipeAction]
    let trailing: [SwipeAction]
    /// What sits behind the row at rest — must be opaque, and must match
    /// whatever the row is inside (a card, a plain screen), or the strip of
    /// row hiding the action tiles reads as a mismatched patch.
    let background: Color
    @ViewBuilder let content: Content

    @State private var offset: CGFloat = 0
    @State private var startOffset: CGFloat = 0
    private let width: CGFloat = 76

    public init(leading: [SwipeAction] = [], trailing: [SwipeAction] = [], background: Color = BColor.background, @ViewBuilder content: () -> Content) {
        self.leading = leading
        self.trailing = trailing
        self.background = background
        self.content = content()
    }

    private var leadingWidth: CGFloat { CGFloat(leading.count) * width }
    private var trailingWidth: CGFloat { CGFloat(trailing.count) * width }

    public var body: some View {
        ZStack {
            HStack(spacing: 0) {
                ForEach(Array(leading.enumerated()), id: \.offset) { index, action in
                    actionView(action, revealed: offset, roundedLeft: index == 0, roundedRight: false)
                }
                Spacer(minLength: 0)
                ForEach(Array(trailing.enumerated()), id: \.offset) { index, action in
                    actionView(action, revealed: -offset, roundedLeft: false, roundedRight: index == trailing.count - 1)
                }
            }
            content
                .background(background)
                .offset(x: offset)
                .gesture(
                    DragGesture(minimumDistance: 16)
                        .onChanged { value in
                            guard abs(value.translation.width) > abs(value.translation.height) else { return }
                            guard !leading.isEmpty || !trailing.isEmpty else { return }
                            var proposed = startOffset + value.translation.width
                            if proposed > 0, leading.isEmpty { proposed = 0 }
                            if proposed < 0, trailing.isEmpty { proposed = 0 }
                            offset = max(-trailingWidth, min(leadingWidth, proposed))
                        }
                        .onEnded { value in
                            let opened = abs(offset) > width / 2
                            withAnimation(.snappy) { offset = opened ? (offset > 0 ? leadingWidth : -trailingWidth) : 0 }
                            startOffset = opened ? offset : 0
                        }
                )
        }
        .clipped()
    }

    /// Only the outer edge of the strip is rounded, so a group of tiles
    /// reads as one shape (matching the card it swipes over), not a run of
    /// raw rectangles.
    private func actionView(_ action: SwipeAction, revealed: CGFloat, roundedLeft: Bool, roundedRight: Bool) -> some View {
        Button {
            withAnimation(.snappy) { offset = 0 }
            startOffset = 0
            action.action()
        } label: {
            VStack(spacing: 3) {
                Ph(action.icon, .bold, size: 16).foregroundStyle(.white)
                    .frame(width: 28, height: 28).background(.white.opacity(0.18), in: Circle())
                Text(action.title).bFont(.caption).foregroundStyle(.white)
            }
            .frame(width: width)
            .frame(maxHeight: .infinity)
            .background(
                action.tint,
                in: UnevenRoundedRectangle(
                    topLeadingRadius: roundedLeft ? BRadius.md : 0,
                    bottomLeadingRadius: roundedLeft ? BRadius.md : 0,
                    bottomTrailingRadius: roundedRight ? BRadius.md : 0,
                    topTrailingRadius: roundedRight ? BRadius.md : 0
                )
            )
        }
        .buttonStyle(.plain)
        .opacity(revealed > 8 ? 1 : 0)
    }
}
