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

/// Wraps any row content with an optional action revealed on each edge.
/// The content keeps its own layout untouched; only an `offset` is applied.
public struct SwipeableRow<Content: View>: View {
    let leading: SwipeAction?
    let trailing: SwipeAction?
    @ViewBuilder let content: Content

    @State private var offset: CGFloat = 0
    @State private var startOffset: CGFloat = 0
    private let actionWidth: CGFloat = 84

    public init(leading: SwipeAction? = nil, trailing: SwipeAction? = nil, @ViewBuilder content: () -> Content) {
        self.leading = leading
        self.trailing = trailing
        self.content = content()
    }

    public var body: some View {
        ZStack {
            HStack(spacing: 0) {
                if let leading { actionView(leading, revealed: offset) }
                Spacer(minLength: 0)
                if let trailing { actionView(trailing, revealed: -offset) }
            }
            content
                .background(BColor.background)
                .offset(x: offset)
                .gesture(
                    DragGesture(minimumDistance: 12)
                        .onChanged { value in
                            guard leading != nil || trailing != nil else { return }
                            var proposed = startOffset + value.translation.width
                            if proposed > 0, leading == nil { proposed = 0 }
                            if proposed < 0, trailing == nil { proposed = 0 }
                            offset = max(-actionWidth, min(actionWidth, proposed))
                        }
                        .onEnded { value in
                            let opened = abs(offset) > actionWidth / 2
                            withAnimation(.snappy) { offset = opened ? (offset > 0 ? actionWidth : -actionWidth) : 0 }
                            startOffset = opened ? offset : 0
                        }
                )
        }
        .clipped()
    }

    private func actionView(_ action: SwipeAction, revealed: CGFloat) -> some View {
        Button {
            withAnimation(.snappy) { offset = 0 }
            startOffset = 0
            action.action()
        } label: {
            VStack(spacing: 2) {
                Ph(action.icon, .bold, size: 18)
                Text(action.title).bFont(.caption)
            }
            .foregroundStyle(.white)
            .frame(width: actionWidth)
            .frame(maxHeight: .infinity)
            .background(action.tint)
        }
        .buttonStyle(.plain)
        .opacity(revealed > 8 ? 1 : 0)
    }
}
