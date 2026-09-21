import SwiftUI

/// Six code boxes filled from a code string. The string is edited by a
/// hidden text field the owning screen focuses; this view only renders.
public struct OTPBoxes: View {
    private let code: String
    private let length: Int
    private let hasError: Bool

    public init(code: String, length: Int = 6, hasError: Bool = false) {
        self.code = code
        self.length = length
        self.hasError = hasError
    }

    public var body: some View {
        HStack(spacing: BSpacing.xs) {
            ForEach(0..<length, id: \.self) { index in
                let digit = index < code.count ? String(Array(code)[index]) : ""
                Text(digit)
                    .bFont(.title)
                    .foregroundStyle(BColor.textPrimary)
                    .frame(maxWidth: .infinity, minHeight: BSize.field + 4)
                    .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
                    .overlay(
                        RoundedRectangle(cornerRadius: BRadius.md)
                            .strokeBorder(borderColor(index), lineWidth: 2)
                    )
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text("\(code.count) of \(length)", bundle: .module))
    }

    private func borderColor(_ index: Int) -> Color {
        if hasError { return BColor.danger }
        return index == min(code.count, length - 1) ? BColor.accent : Color.clear
    }
}
