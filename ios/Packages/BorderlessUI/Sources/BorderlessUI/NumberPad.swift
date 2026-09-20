import SwiftUI
import UIKit

/// Our own numeric keypad, so the PIN never goes through the system
/// keyboard (no autocorrect, no keyboard cache, no third-party keyboards).
/// Plain large digits with light haptics, no key backgrounds.
public struct NumberPad: View {
    private let rowHeight: CGFloat
    private let onDecimal: (() -> Void)?
    private let onDigit: (Int) -> Void
    private let onDelete: () -> Void

    /// Pass `onDecimal` to show a decimal-point key in the empty corner
    /// (amount entry); `rowHeight` lets dense screens use a shorter pad.
    public init(
        rowHeight: CGFloat = BSize.keypadRow,
        onDecimal: (() -> Void)? = nil,
        onDigit: @escaping (Int) -> Void,
        onDelete: @escaping () -> Void
    ) {
        self.rowHeight = rowHeight
        self.onDecimal = onDecimal
        self.onDigit = onDigit
        self.onDelete = onDelete
    }

    public var body: some View {
        VStack(spacing: 0) {
            ForEach([[1, 2, 3], [4, 5, 6], [7, 8, 9]], id: \.self) { row in
                HStack(spacing: 0) {
                    ForEach(row, id: \.self) { digit in key(String(digit)) { onDigit(digit) } }
                }
            }
            HStack(spacing: 0) {
                if let onDecimal {
                    key(Locale.current.decimalSeparator ?? ".", action: onDecimal)
                } else {
                    // Fixed height: a bare Color.clear is vertically flexible and would
                    // stretch this row, pushing "0" far below the other keys.
                    Color.clear.frame(maxWidth: .infinity).frame(height: rowHeight)
                }
                key("0") { onDigit(0) }
                Button {
                    UIImpactFeedbackGenerator(style: .light).impactOccurred()
                    onDelete()
                } label: {
                    Image(systemName: "delete.left")
                        .font(.system(size: 24, weight: .regular))
                        .foregroundStyle(BColor.textPrimary)
                        .frame(maxWidth: .infinity).frame(height: rowHeight)
                        .contentShape(Rectangle())
                }
                .buttonStyle(PressScaleStyle())
                .accessibilityLabel(Text("Delete", bundle: .module))
            }
        }
    }

    private func key(_ label: String, action: @escaping () -> Void) -> some View {
        Button {
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            action()
        } label: {
            Text(label)
                .bFont(.keypad)
                .foregroundStyle(BColor.textPrimary)
                .frame(maxWidth: .infinity).frame(height: rowHeight)
                .contentShape(Rectangle())
        }
        .buttonStyle(PressScaleStyle())
    }
}
