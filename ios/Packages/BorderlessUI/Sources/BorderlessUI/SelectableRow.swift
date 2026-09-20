import SwiftUI

/// A tappable row with a trailing checkmark, used for single-choice lists.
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
                    Text(title).bFont(.headline).foregroundStyle(BColor.textPrimary)
                    if let subtitle {
                        Text(subtitle).bFont(.callout).foregroundStyle(BColor.textSecondary)
                    }
                }
                .multilineTextAlignment(.leading)
                Spacer(minLength: BSpacing.sm)
                Image(systemName: isSelected ? "checkmark.circle.fill" : "circle")
                    .font(.title3)
                    .foregroundStyle(isSelected ? BColor.brand : BColor.separator)
            }
            .padding(BSpacing.md)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            .overlay(
                RoundedRectangle(cornerRadius: BRadius.md)
                    .strokeBorder(isSelected ? BColor.brand : BColor.separator, lineWidth: isSelected ? 2 : 1)
            )
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(isSelected ? .isSelected : [])
    }
}
