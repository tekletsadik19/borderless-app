import SwiftUI

/// PIN progress: outlined dots that fill with the brand gradient as digits
/// arrive. Never the digits. On error they turn red, shake and buzz.
public struct PinDots: View {
    private let length: Int
    private let filled: Int
    private let hasError: Bool
    @State private var shakes: CGFloat = 0

    public init(length: Int = 6, filled: Int, hasError: Bool = false) {
        self.length = length
        self.filled = filled
        self.hasError = hasError
    }

    public var body: some View {
        HStack(spacing: 20) {
            ForEach(0..<length, id: \.self) { index in
                dot(isFilled: index < filled)
            }
        }
        .modifier(ShakeEffect(shakes: shakes))
        .sensoryFeedback(.error, trigger: hasError) { _, isError in isError }
        .onChange(of: hasError) { _, isError in
            if isError { withAnimation(.linear(duration: 0.45)) { shakes += 1 } }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text("\(filled) of \(length)", bundle: .module, comment: "PIN entry progress for VoiceOver"))
    }

    private func dot(isFilled: Bool) -> some View {
        Circle()
            .fill(isFilled ? AnyShapeStyle(hasError ? AnyShapeStyle(BColor.danger) : AnyShapeStyle(BGradient.accent)) : AnyShapeStyle(Color.clear))
            .overlay(Circle().strokeBorder(outline(isFilled: isFilled), lineWidth: 1.5))
            .frame(width: 16, height: 16)
            .scaleEffect(isFilled ? 1.12 : 1)
            .animation(.spring(response: 0.25, dampingFraction: 0.55), value: isFilled)
    }

    private func outline(isFilled: Bool) -> Color {
        if isFilled { return .clear }
        return hasError ? BColor.danger : BColor.textSecondary.opacity(0.45)
    }
}

/// Horizontal shake: three quick swings that settle at zero.
private struct ShakeEffect: GeometryEffect {
    var shakes: CGFloat
    var animatableData: CGFloat {
        get { shakes }
        set { shakes = newValue }
    }

    func effectValue(size: CGSize) -> ProjectionTransform {
        ProjectionTransform(CGAffineTransform(translationX: 9 * sin(shakes * .pi * 6), y: 0))
    }
}
