import BorderlessUI
import SwiftUI

/// The "it worked" mark: a fresh emerald disc with a soft halo and a confident
/// check that draws itself in. Used wherever money has moved or an action has
/// finished. Still (already drawn) when Reduce Motion is on.
///
/// The greens here are for a filled shape, not for text, so they are brighter
/// than the `BColor.success` token, which is kept dark enough to read as text.
struct SuccessBadge: View {
    var size: CGFloat = 88
    @State private var popped = false
    @State private var drawn = false
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private static let bright = Color(red: 0.25, green: 0.85, blue: 0.56)
    private static let deep = Color(red: 0.06, green: 0.62, blue: 0.36)

    var body: some View {
        ZStack {
            Circle().fill(Self.deep.opacity(0.07)).frame(width: size * 1.55, height: size * 1.55)
                .scaleEffect(popped ? 1 : 0.55).opacity(popped ? 1 : 0)
            Circle().fill(Self.deep.opacity(0.13)).frame(width: size * 1.26, height: size * 1.26)
                .scaleEffect(popped ? 1 : 0.6).opacity(popped ? 1 : 0)
            Circle()
                .fill(LinearGradient(colors: [Self.bright, Self.deep], startPoint: .topLeading, endPoint: .bottomTrailing))
                .frame(width: size, height: size)
                .shadow(color: Self.deep.opacity(0.28), radius: 10, y: 4)
                .scaleEffect(popped ? 1 : 0.4)
            CheckShape()
                .trim(from: 0, to: drawn ? 1 : 0)
                .stroke(Color.white, style: StrokeStyle(lineWidth: size * 0.08, lineCap: .round, lineJoin: .round))
                .frame(width: size * 0.4, height: size * 0.29)
        }
        .frame(width: size * 1.55, height: size * 1.55)
        .accessibilityHidden(true)
        .onAppear {
            guard !reduceMotion else { popped = true; drawn = true; return }
            withAnimation(.spring(response: 0.5, dampingFraction: 0.68)) { popped = true }
            withAnimation(.easeOut(duration: 0.35).delay(0.2)) { drawn = true }
        }
    }
}

private struct CheckShape: Shape {
    func path(in rect: CGRect) -> Path {
        var path = Path()
        path.move(to: CGPoint(x: rect.minX, y: rect.height * 0.55))
        path.addLine(to: CGPoint(x: rect.width * 0.36, y: rect.maxY))
        path.addLine(to: CGPoint(x: rect.maxX, y: rect.minY))
        return path
    }
}
