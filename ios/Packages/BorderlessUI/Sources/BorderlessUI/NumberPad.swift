import SwiftUI

/// Our own numeric keypad, so the PIN never goes through the system
/// keyboard (no autocorrect, no keyboard cache, no third-party keyboards).
public struct NumberPad: View {
    private let onDigit: (Int) -> Void
    private let onDelete: () -> Void

    public init(onDigit: @escaping (Int) -> Void, onDelete: @escaping () -> Void) {
        self.onDigit = onDigit
        self.onDelete = onDelete
    }

    public var body: some View {
        VStack(spacing: BSpacing.sm) {
            ForEach([[1, 2, 3], [4, 5, 6], [7, 8, 9]], id: \.self) { row in
                HStack(spacing: BSpacing.sm) {
                    ForEach(row, id: \.self) { digit in key(String(digit)) { onDigit(digit) } }
                }
            }
            HStack(spacing: BSpacing.sm) {
                Color.clear.frame(maxWidth: .infinity, minHeight: 56)
                key("0") { onDigit(0) }
                Button(action: onDelete) {
                    Image(systemName: "delete.left")
                        .font(.title3)
                        .foregroundStyle(BColor.textPrimary)
                        .frame(maxWidth: .infinity, minHeight: 56)
                }
                .accessibilityLabel(Text("Delete", bundle: .module))
            }
        }
    }

    private func key(_ label: String, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Text(label)
                .bFont(.title)
                .foregroundStyle(BColor.textPrimary)
                .frame(maxWidth: .infinity, minHeight: 56)
                .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
        }
        .buttonStyle(.plain)
    }
}
