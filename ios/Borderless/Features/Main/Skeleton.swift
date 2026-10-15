import BorderlessUI
import SwiftUI

/// A placeholder for something still loading: a visible block with a soft light
/// sweeping across it, so the screen reads as "working on it", not blank or
/// broken. Still (no sweep) when Reduce Motion is on.
struct SkeletonBlock: View {
    var width: CGFloat?
    var height: CGFloat
    var radius: CGFloat = 8
    var circle = false
    @State private var sweep = false
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: circle ? height / 2 : radius, style: .continuous)
        shape.fill(BColor.separator.opacity(scheme == .dark ? 0.9 : 0.7))
            .frame(width: circle ? height : width, height: height)
            .overlay {
                if !reduceMotion {
                    GeometryReader { proxy in
                        LinearGradient(
                            colors: [.clear, Color.white.opacity(scheme == .dark ? 0.10 : 0.65), .clear],
                            startPoint: .leading, endPoint: .trailing
                        )
                        .frame(width: max(proxy.size.width * 0.6, 40))
                        .offset(x: sweep ? proxy.size.width : -proxy.size.width * 0.6)
                    }
                    .clipShape(shape)
                }
            }
            .onAppear {
                guard !reduceMotion else { return }
                withAnimation(.linear(duration: 1.4).repeatForever(autoreverses: false)) { sweep = true }
            }
            .accessibilityHidden(true)
    }
}
