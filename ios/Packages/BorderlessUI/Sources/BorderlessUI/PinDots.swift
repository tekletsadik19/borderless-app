import SwiftUI

/// PIN progress. Solid dots, never the digits. Turns red on error.
public struct PinDots: View {
    private let length: Int
    private let filled: Int
    private let hasError: Bool

    public init(length: Int = 6, filled: Int, hasError: Bool = false) {
        self.length = length
        self.filled = filled
        self.hasError = hasError
    }

    public var body: some View {
        HStack(spacing: BSpacing.md) {
            ForEach(0..<length, id: \.self) { index in
                Circle()
                    .fill(color(for: index))
                    .frame(width: 14, height: 14)
                    .scaleEffect(index < filled ? 1.15 : 1)
                    .animation(.spring(response: 0.25, dampingFraction: 0.6), value: filled)
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text("\(filled) of \(length)", bundle: .module, comment: "PIN entry progress for VoiceOver"))
    }

    private func color(for index: Int) -> Color {
        if hasError { return BColor.danger.opacity(index < filled ? 1 : 0.25) }
        return index < filled ? BColor.ink : BColor.separator
    }
}
