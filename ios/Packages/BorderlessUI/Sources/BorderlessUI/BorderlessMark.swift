import SwiftUI

/// The Borderless mark: a rounded square whose border is open at one
/// corner (a border with a gap: "borderless"), with a dot inside for the
/// person and the money passing through.
public struct BorderlessMark: View {
    private let size: CGFloat
    private let color: AnyShapeStyle
    private let dot: Color

    public init(size: CGFloat = 40, color: AnyShapeStyle = AnyShapeStyle(BGradient.accent), dot: Color = BColor.gold) {
        self.size = size
        self.color = color
        self.dot = dot
    }

    public var body: some View {
        ZStack {
            RoundedRectangle(cornerRadius: size * 0.3, style: .continuous)
                .trim(from: 0.08, to: 0.92)
                .stroke(color, style: StrokeStyle(lineWidth: size * 0.13, lineCap: .round))
                .rotationEffect(.degrees(-45))
            Circle().fill(dot).frame(width: size * 0.26, height: size * 0.26)
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }
}
