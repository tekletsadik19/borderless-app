import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Talk to a person (#17): the promise the whole app makes, so it is never
/// more than a tap away and always says how long a reply takes.
struct ChatView: View {
    @State var model: ChatViewModel
    @Environment(\.dismiss) private var dismiss
    @FocusState private var focused: Bool

    var body: some View {
        VStack(spacing: 0) {
            header
            expectation
            messageList
            composer
        }
        .background(BColor.background)
    }

    private var header: some View {
        HStack {
            VStack(alignment: .leading, spacing: 2) {
                Text("Support").bFont(.title).foregroundStyle(BColor.textPrimary)
                if let summary = model.transferSummary {
                    Text(verbatim: summary).bFont(.caption).foregroundStyle(BColor.textSecondary)
                }
            }
            Spacer()
            Button { dismiss() } label: {
                Ph(.x, .bold, size: 18).foregroundStyle(BColor.textPrimary)
                    .frame(width: BSize.avatar, height: BSize.avatar)
                    .background(BColor.surface, in: Circle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(Text("Close"))
        }
        .padding(BSpacing.lg)
    }

    private var expectation: some View {
        HStack(spacing: BSpacing.xs) {
            Ph(.clock, .regular, size: 16).foregroundStyle(BColor.textSecondary).accessibilityHidden(true)
            Text(verbatim: ChatViewModel.responseTime).bFont(.caption).foregroundStyle(BColor.textSecondary)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 0)
        }
        .padding(.horizontal, BSpacing.lg).padding(.bottom, BSpacing.xs)
    }

    private var messageList: some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(spacing: BSpacing.xs) {
                    ForEach(model.messages) { message in
                        bubble(message).id(message.id)
                    }
                    if model.agentIsTyping {
                        Text("Hana is typing…").bFont(.caption).foregroundStyle(BColor.textSecondary)
                            .frame(maxWidth: .infinity, alignment: .leading).id("typing")
                    }
                }
                .padding(.horizontal, BSpacing.lg).padding(.vertical, BSpacing.sm)
            }
            .scrollDismissesKeyboard(.interactively)
            .onChange(of: model.messages.count) { scrollToEnd(proxy) }
            .onChange(of: model.agentIsTyping) { scrollToEnd(proxy) }
            .onAppear { scrollToEnd(proxy) }
        }
    }

    private func scrollToEnd(_ proxy: ScrollViewProxy) {
        withAnimation { proxy.scrollTo(model.agentIsTyping ? "typing" : model.messages.last?.id, anchor: .bottom) }
    }

    private func bubble(_ message: ChatMessage) -> some View {
        let mine = message.sender == .user
        return VStack(alignment: mine ? .trailing : .leading, spacing: 3) {
            Text(verbatim: message.text).bFont(.body)
                .foregroundStyle(mine ? BColor.onInk : BColor.textPrimary)
                .padding(.horizontal, BSpacing.sm).padding(.vertical, BSpacing.xs)
                .background(mine ? BColor.ink : BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            if mine { deliveryNote(message) }
        }
        .frame(maxWidth: .infinity, alignment: mine ? .trailing : .leading)
        .accessibilityElement(children: .combine)
    }

    @ViewBuilder private func deliveryNote(_ message: ChatMessage) -> some View {
        switch message.delivery {
        case .sending: Text("Sending…").bFont(.caption).foregroundStyle(BColor.textSecondary)
        case .sent: Text("Sent").bFont(.caption).foregroundStyle(BColor.textSecondary)
        case .failed:
            Button { Task { await model.retry(message) } } label: {
                Text("Couldn't send. Tap to try again").bFont(.caption).foregroundStyle(BColor.danger)
                    .frame(minHeight: 32)
            }
            .buttonStyle(.plain)
        }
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
