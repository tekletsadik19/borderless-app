import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// One conversation (#36/#37): text and live transfer cards, oldest first.
struct ChatPayThreadView: View {
    @State var model: ChatPayThreadViewModel
    let recipientName: String
    let onOpenTransfer: (Transfer) -> Void
    @Environment(\.dismiss) private var dismiss
    @Environment(\.locale) private var locale
    @FocusState private var focused: Bool

    var body: some View {
        VStack(spacing: 0) {
            header
            messages
            composer
        }
        .background(BColor.background)
        .task { await model.load() }
        .onDisappear { model.stopWatching() }
    }

    private var header: some View {
        HStack {
            Text(verbatim: recipientName).bFont(.title).foregroundStyle(BColor.textPrimary)
            Spacer()
            Button { dismiss() } label: {
                Ph(.x, .bold, size: 18).foregroundStyle(BColor.textPrimary)
                    .frame(width: BSize.avatar, height: BSize.avatar).background(BColor.surface, in: Circle())
            }
            .buttonStyle(.plain).accessibilityLabel(Text("Close"))
        }
        .padding(BSpacing.lg)
    }

    private var messages: some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(spacing: BSpacing.xs) {
                    ForEach(model.thread?.messages ?? []) { message in
                        bubble(message).id(message.id)
                    }
                }
                .padding(.horizontal, BSpacing.lg)
            }
            .scrollDismissesKeyboard(.interactively)
            .onChange(of: model.thread?.messages.count) { withAnimation { proxy.scrollTo(model.thread?.messages.last?.id, anchor: .bottom) } }
            .onAppear { proxy.scrollTo(model.thread?.messages.last?.id, anchor: .bottom) }
        }
    }

    @ViewBuilder private func bubble(_ message: ChatPayMessage) -> some View {
        switch message {
        case .text(let text): textBubble(text)
        case .transferCard(let card): transferBubble(card)
        }
    }

    private func textBubble(_ text: ChatPayText) -> some View {
        Text(verbatim: text.body).bFont(.body)
            .foregroundStyle(text.isMine ? BColor.onInk : BColor.textPrimary)
            .padding(.horizontal, BSpacing.sm).padding(.vertical, BSpacing.xs)
            .background(text.isMine ? BColor.ink : BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            .frame(maxWidth: .infinity, alignment: text.isMine ? .trailing : .leading)
    }

    /// The live-updating card from #37: same tone/status vocabulary as Activity.
    private func transferBubble(_ card: ChatPayTransferCard) -> some View {
        let transfer = model.liveTransfers[card.transferID]
        return Button { if let transfer { onOpenTransfer(transfer) } } label: {
            HStack(spacing: BSpacing.sm) {
                Ph(.paperPlaneTilt, .fill, size: 20).foregroundStyle(BColor.accent)
                    .frame(width: 40, height: 40).background(BColor.background, in: Circle())
                VStack(alignment: .leading, spacing: 2) {
                    Text(transfer?.receive.formatted(in: locale) ?? String(localized: "Transfer", locale: locale))
                        .bFont(.headline).foregroundStyle(BColor.textPrimary)
                    if let transfer { StatusPill(status: transfer.status) }
                }
                Spacer(minLength: 0)
                Ph(.caretRight, .bold, size: 12).foregroundStyle(BColor.textSecondary)
            }
            .padding(BSpacing.sm)
            .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            .frame(maxWidth: .infinity, alignment: card.isMine ? .trailing : .leading)
        }
        .buttonStyle(.plain)
        .disabled(transfer == nil)
        .accessibilityElement(children: .combine)
    }

    private var composer: some View {
        HStack(spacing: BSpacing.xs) {
            TextField("Write a message", text: $model.draft, axis: .vertical)
                .lineLimit(1...4).focused($focused).bFont(.body)
                .padding(.horizontal, BSpacing.sm).padding(.vertical, BSpacing.xs)
                .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            Button { Task { await model.sendDraft() } } label: {
                Ph(.paperPlaneTilt, .fill, size: 20).foregroundStyle(BColor.onInk)
                    .frame(width: 44, height: 44)
                    .background(model.canSend ? BColor.ink : BColor.textSecondary.opacity(0.4), in: Circle())
            }
            .disabled(!model.canSend)
            .accessibilityLabel(Text("Send message"))
        }
        .padding(BSpacing.lg)
    }
}
