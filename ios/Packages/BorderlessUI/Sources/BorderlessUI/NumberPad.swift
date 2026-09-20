import SwiftUI
import UIKit

/// Our own numeric keypad, so the PIN never goes through the system
/// keyboard (no autocorrect, no keyboard cache, no third-party keyboards).
/// Plain large digits with light haptics, no key backgrounds.
public struct NumberPad: View {
    private let onDigit: (Int) -> Void
    private let onDelete: () -> Void

    public init(onDigit: @escaping (Int) -> Void, onDelete: @escaping () -> Void) {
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
                Color.clear.frame(maxWidth: .infinity, minHeight: 72)
                key("0") { onDigit(0) }
                Button {
                    UIImpactFeedbackGenerator(style: .light).impactOccurred()
                    onDelete()
                } label: {
                    Image(systemName: "delete.left")
                        .font(.system(size: 24, weight: .regular))
                        .foregroundStyle(BColor.textPrimary)
                        .frame(maxWidth: .infinity, minHeight: 72)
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
                .frame(maxWidth: .infinity, minHeight: 72)
                .contentShape(Rectangle())
        }
        .buttonStyle(PressScaleStyle())
    }
}
