import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Every recipient thread (#36): the entry point into Chat Pay. Recipients
/// with a message or a transfer card sort to the top.
struct ChatPayThreadListView: View {
    @State var model: ChatPayListViewModel
    let onOpen: (ChatPayThread) -> Void
    @Environment(\.dismiss) private var dismiss
    @Environment(\.locale) private var locale

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: BSpacing.md) {
                HStack {
                    ScreenHeading("Messages")
                    Button { dismiss() } label: {
                        Ph(.x, .bold, size: 18).foregroundStyle(BColor.textPrimary)
                            .frame(width: BSize.avatar, height: BSize.avatar).background(BColor.surface, in: Circle())
                    }
                    .buttonStyle(.plain).accessibilityLabel(Text("Close"))
                }
                if model.threads.isEmpty && !model.isLoading {
                    Text("Add a recipient to start a conversation.").bFont(.callout).foregroundStyle(BColor.textSecondary)
                }
                VStack(spacing: 0) {
                    ForEach(model.threads) { thread in row(thread) }
                }
            }
            .padding(BSpacing.lg)
        }
        .background(BColor.background)
        .task { await model.load() }
    }

    private func row(_ thread: ChatPayThread) -> some View {
        Button { onOpen(thread) } label: {
            HStack(spacing: BSpacing.sm) {
                Text(ActivityFormat.initials(thread.recipientName)).bFont(.headline).foregroundStyle(BColor.accent)
                    .frame(width: 48, height: 48).background(BColor.surface, in: Circle()).accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 2) {
                    Text(verbatim: thread.recipientName).bFont(.headline).foregroundStyle(BColor.textPrimary)
                    Text(preview(thread)).bFont(.callout).foregroundStyle(BColor.textSecondary).lineLimit(1)
                }
                Spacer(minLength: BSpacing.xs)
                if let time = timeText(thread) {
                    Text(time).bFont(.caption).foregroundStyle(BColor.textSecondary)
                }
                Ph(.caretRight, .bold, size: 12).foregroundStyle(BColor.textSecondary)
            }
            .frame(minHeight: 64).contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
    }

    private func timeText(_ thread: ChatPayThread) -> String? {
        guard let sentAt = thread.messages.last?.sentAt else { return nil }
        return ActivityFormat.day(sentAt, locale: locale)
    }

    private func preview(_ thread: ChatPayThread) -> String {
        switch thread.messages.last {
        case .text(let m): m.body
        case .transferCard: String(localized: "Transfer", locale: locale)
        case .moneyRequest(let r) where r.status == .pending && !r.isMine:
            String(localized: "Asked for \(r.amount.formatted(in: locale))", locale: locale)
        case .moneyRequest: String(localized: "Money request", locale: locale)
        case nil: String(localized: "No messages yet", locale: locale)
        }
    }
}
