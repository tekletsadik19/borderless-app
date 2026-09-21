import SwiftUI
import UIKit

/// Our own numeric keypad, so a PIN never goes through the system keyboard
/// (no autocorrect, no keyboard cache, no third-party keyboards).
///
/// - `.round`: circular keys with a soft fill, like a phone or ATM keypad, so
///   it is obvious where to press. Used for PINs.
/// - `.plain`: large bare digits on a tight grid, for entering money.
public struct NumberPad: View {
    public enum Style { case round, plain }

    private let style: Style
    private let keySize: CGFloat
    private let onDecimal: (() -> Void)?
    private let onDigit: (Int) -> Void
    private let onDelete: () -> Void

    /// `keySize` is the key diameter (round) or row height (plain), always at
    /// least the 44pt minimum touch target. Pass `onDecimal` to show a
    /// decimal-point key in the empty corner.
    public init(
        style: Style = .round,
        keySize: CGFloat = 76,
        onDecimal: (() -> Void)? = nil,
        onDigit: @escaping (Int) -> Void,
        onDelete: @escaping () -> Void
    ) {
        self.style = style
        self.keySize = max(44, keySize)
        self.onDecimal = onDecimal
        self.onDigit = onDigit
        self.onDelete = onDelete
    }

    public var body: some View {
        Grid(horizontalSpacing: style == .round ? 22 : 0, verticalSpacing: style == .round ? 14 : 0) {
            ForEach([[1, 2, 3], [4, 5, 6], [7, 8, 9]], id: \.self) { row in
                GridRow { ForEach(row, id: \.self) { digit in key(String(digit)) { onDigit(digit) } } }
            }
            GridRow {
                if let onDecimal {
                    key(Locale.current.decimalSeparator ?? ".", emphasised: true, action: onDecimal)
                } else {
                    Color.clear.frame(width: cell.width, height: cell.height)
                }
                key("0") { onDigit(0) }
                deleteKey
            }
        }
        .frame(maxWidth: .infinity)
    }

    private var cell: CGSize {
        style == .round ? CGSize(width: keySize, height: keySize) : CGSize(width: 110, height: keySize)
    }

    private func key(_ label: String, emphasised: Bool = false, action: @escaping () -> Void) -> some View {
        Button {
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            action()
        } label: {
            keyLabel(label, emphasised: emphasised)
                .foregroundStyle(BColor.textPrimary)
                .frame(width: cell.width, height: cell.height)
                .background { if style == .round { Circle().fill(BColor.surface) } }
                .contentShape(style == .round ? AnyShape(Circle()) : AnyShape(Rectangle()))
        }
        .buttonStyle(KeyPressStyle(round: style == .round))
    }

    @ViewBuilder
    private func keyLabel(_ label: String, emphasised: Bool) -> some View {
        if emphasised {
            // A bare "." is tiny and sits on the baseline: draw it large and centred.
            Text(label).font(.system(size: 44, weight: .bold)).offset(y: -6)
        } else if style == .plain {
            Text(label).bFont(.keypad).fontWeight(.medium)
        } else {
            Text(label).bFont(.keypad)
        }
    }

    private var deleteKey: some View {
        Button {
            UIImpactFeedbackGenerator(style: .light).impactOccurred()
            onDelete()
        } label: {
            Ph(.backspace, .regular, size: 28)
                .foregroundStyle(BColor.textPrimary)
                .frame(width: cell.width, height: cell.height)
                .contentShape(Rectangle())
        }
        .buttonStyle(KeyPressStyle(round: false))
        .accessibilityLabel(Text("Delete", bundle: .module))
    }
}

/// A key that visibly responds: it dips and tints while held.
private struct KeyPressStyle: ButtonStyle {
    let round: Bool

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .overlay { if round && configuration.isPressed { Circle().fill(BColor.accent.opacity(0.16)) } }
            .scaleEffect(configuration.isPressed ? 0.93 : 1)
            .animation(.easeOut(duration: 0.1), value: configuration.isPressed)
    }
}
