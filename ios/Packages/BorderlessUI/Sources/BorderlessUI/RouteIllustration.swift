import SwiftUI

/// Europe to Ethiopia: two flags joined by a dotted arc with a plane on it.
/// The whole product in one picture.
public struct RouteIllustration: View {
    private let dotted: Color
    private let plane: Color

    public init(dotted: Color = BColor.textSecondary.opacity(0.55), plane: Color = BColor.accent) {
        self.dotted = dotted
        self.plane = plane
    }

    public var body: some View {
        GeometryReader { proxy in
            let w = proxy.size.width
            let h = proxy.size.height
            let flag: CGFloat = min(h * 0.62, 52)
            let left = CGPoint(x: flag / 2, y: h - flag / 2)
            let right = CGPoint(x: w - flag / 2, y: h - flag / 2)
            let control = CGPoint(x: w / 2, y: -h * 0.35)
            let mid = CGPoint(x: (left.x + 2 * control.x + right.x) / 4, y: (left.y + 2 * control.y + right.y) / 4)
            ZStack {
                Path { p in
                    p.move(to: CGPoint(x: left.x + flag * 0.55, y: left.y - flag * 0.25))
                    p.addQuadCurve(to: CGPoint(x: right.x - flag * 0.55, y: right.y - flag * 0.25), control: control)
                }
                .stroke(dotted, style: StrokeStyle(lineWidth: 2, lineCap: .round, dash: [1, 7]))
                FlagIcon(regionCode: "EU", size: flag).position(left)
                FlagIcon(regionCode: "ET", size: flag).position(right)
                Ph(.paperPlaneTilt, .fill, size: 22)
                    .foregroundStyle(plane)
                    .rotationEffect(.degrees(20))
                    .position(mid)
            }
        }
        .accessibilityHidden(true)
    }
}
