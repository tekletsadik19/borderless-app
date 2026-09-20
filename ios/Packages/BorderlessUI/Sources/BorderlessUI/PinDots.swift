import SwiftUI

/// Filled/empty dots showing PIN progress. Never reveals the digits.
public struct PinDots: View {
    private let length: Int
    private let filled: Int

    public init(length: Int = 6, filled: Int) {
        self.length = length
        self.filled = filled
    }

    public var body: some View {
        HStack(spacing: BSpacing.md) {
            ForEach(0..<length, id: \.self) { index in
                Circle()
                    .fill(index < filled ? BColor.brand : Color.clear)
                    .overlay(Circle().strokeBorder(index < filled ? BColor.brand : BColor.separator, lineWidth: 1.5))
                    .frame(width: 16, height: 16)
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text("\(filled) of \(length)", bundle: .module, comment: "PIN entry progress for VoiceOver"))
    }
}
