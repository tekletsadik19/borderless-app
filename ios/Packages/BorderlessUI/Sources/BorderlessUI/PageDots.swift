import SwiftUI

/// Carousel position indicator; the active dot stretches into a pill.
public struct PageDots: View {
    private let count: Int
    private let current: Int
    private let onDark: Bool

    public init(count: Int, current: Int, onDark: Bool = false) {
        self.count = count
        self.current = current
        self.onDark = onDark
    }

    public var body: some View {
        HStack(spacing: BSpacing.xs) {
            ForEach(0..<count, id: \.self) { index in
                Capsule()
                    .fill(index == current ? (onDark ? BColor.onHero : BColor.ink) : (onDark ? BColor.onHeroSecondary.opacity(0.4) : BColor.separator))
                    .frame(width: index == current ? 24 : 8, height: 8)
            }
        }
        .animation(.easeInOut(duration: 0.2), value: current)
        .accessibilityElement(children: .ignore)
        .accessibilityValue(Text("\(current + 1) of \(count)", bundle: .module))
    }
}
