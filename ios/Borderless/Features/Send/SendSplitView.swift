import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Wide enough to show recipients beside the amount: an unfolded foldable or a
/// landscape phone.
enum SendLayout {
    static let twoPaneWidth: CGFloat = 760
}

/// The left pane of the two-pane Send: who it goes to, chosen while the amount
/// is typed on the right. Picking someone files them as the preferred
/// recipient, so Continue skips the recipient step, the same path Siri uses.
struct RecipientSidebar: View {
    let model: SendViewModel

    var body: some View {
        let state = model.state
        ScrollView {
            VStack(alignment: .leading, spacing: BSpacing.md) {
                Text("Who are you sending to?").bFont(.title).foregroundStyle(BColor.textPrimary)
                    .accessibilityAddTraits(.isHeader)
                if state.isLoadingRecipients {
                    ProgressView().frame(maxWidth: .infinity).padding(.vertical, BSpacing.lg)
                } else if state.recipients.isEmpty {
                    Text("No recipients yet. Add the person you're sending to.")
                        .bFont(.callout).foregroundStyle(BColor.textSecondary)
                        .fixedSize(horizontal: false, vertical: true)
                } else {
                    VStack(spacing: 0) {
                        ForEach(state.recipients) { recipient in
                            row(recipient, selected: state.preferred?.id == recipient.id)
                            if recipient.id != state.recipients.last?.id {
                                Rectangle().fill(BColor.separator).frame(height: 1).padding(.leading, 68)
                            }
                        }
                    }
                    .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
                }
            }
            .padding(.horizontal, ScreenScaffold<EmptyView, EmptyView>.horizontalMargin)
            .padding(.top, BSpacing.xs)
            .padding(.bottom, BSpacing.lg)
        }
        .scrollIndicators(.hidden)
        .task { await model.loadRecipientsIfNeeded() }
    }

    private func row(_ recipient: Recipient, selected: Bool) -> some View {
        Button { model.send(.preferRecipient(selected ? nil : recipient)) } label: {
            HStack(spacing: BSpacing.sm) {
                RecipientAvatar(recipient: recipient)
                VStack(alignment: .leading, spacing: 3) {
                    Text(verbatim: recipient.displayName).bFont(.headline).foregroundStyle(BColor.textPrimary).lineLimit(1)
                    Text(verbatim: "\(recipient.resolvedName) · \(recipient.maskedAccount)").bFont(.caption)
                        .foregroundStyle(BColor.textSecondary).lineLimit(1)
                }
                Spacer(minLength: BSpacing.xs)
                if selected { Ph(.checkCircle, .fill, size: 22).foregroundStyle(BColor.accent) }
            }
            .padding(.horizontal, BSpacing.sm)
            .frame(minHeight: BSize.row)
            .background(selected ? BColor.accent.opacity(0.08) : .clear, in: RoundedRectangle(cornerRadius: BRadius.md))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}
