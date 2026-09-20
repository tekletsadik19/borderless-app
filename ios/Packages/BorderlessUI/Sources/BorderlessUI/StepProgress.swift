import SwiftUI

/// Thin segmented progress bar shown at the top of a multi-step flow.
public struct StepProgress: View {
    private let current: Int
    private let total: Int

    public init(current: Int, total: Int) {
        self.current = current
        self.total = total
    }

    public var body: some View {
        HStack(spacing: BSpacing.xxs) {
            ForEach(0..<total, id: \.self) { index in
                Capsule()
                    .fill(index < current ? BColor.ink : BColor.separator)
                    .frame(height: 4)
            }
        }
        .animation(.easeInOut(duration: 0.25), value: current)
        .accessibilityElement(children: .ignore)
        .accessibilityValue(Text("\(current) of \(total)", bundle: .module))
    }
}
