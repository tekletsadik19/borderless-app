import SwiftUI

/// A plain list row with a trailing checkmark for single-choice lists.
/// No card chrome: rows sit on the page and are separated by hairlines.
public struct SelectableRow: View {
    private let title: String
    private let subtitle: String?
    private let isSelected: Bool
    private let action: () -> Void

    public init(title: String, subtitle: String? = nil, isSelected: Bool, action: @escaping () -> Void) {
        self.title = title
        self.subtitle = subtitle
        self.isSelected = isSelected
        self.action = action
    }

    public var body: some View {
        Button(action: action) {
            HStack(spacing: BSpacing.md) {
                VStack(alignment: .leading, spacing: BSpacing.xxs) {
                    Text(title)
                        .bFont(.headline)
                        .foregroundStyle(BColor.textPrimary)
                    if let subtitle {
                        Text(subtitle).bFont(.callout).foregroundStyle(BColor.textSecondary)
                    }
                }
                .multilineTextAlignment(.leading)
                Spacer(minLength: BSpacing.sm)
                ZStack {
                    Circle().fill(isSelected ? BColor.ink : Color.clear)
                    Circle().strokeBorder(isSelected ? BColor.ink : BColor.separator, lineWidth: 1.5)
                    if isSelected {
                        Image(systemName: "checkmark")
                            .font(.system(size: 12, weight: .bold))
                            .foregroundStyle(BColor.onInk)
                    }
                }
                .frame(width: 26, height: 26)
            }
            .padding(.vertical, BSpacing.md)
            .frame(maxWidth: .infinity, minHeight: BSize.row, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(isSelected ? .isSelected : [])
    }
}
