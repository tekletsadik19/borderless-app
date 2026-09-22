import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// One conversation (#36/#37): text and live transfer cards, oldest first.
struct ChatPayThreadView: View {
    @State var model: ChatPayThreadViewModel
    let recipientName: String
    let onOpenTransfer: (Transfer) -> Void
    /// Opens Send prefilled to this person: the chat is Chat *Pay*, so money is never more than a tap away.
    var onSend: (() -> Void)?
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

    /// An actual app bar: its own background and a hairline edge, so the
    /// screen reads as a place with a top and a bottom, not content floating
    /// on the same flat background as everything behind it.
    private var header: some View {
        VStack(spacing: 0) {
            HStack(spacing: BSpacing.sm) {
                Button { dismiss() } label: {
                    Ph(.caretLeft, .bold, size: 20).foregroundStyle(BColor.accent)
                        .frame(width: 44, height: 44).contentShape(Rectangle())
                }
                .buttonStyle(.plain).accessibilityLabel(Text("Close"))
                Text(ActivityFormat.initials(recipientName)).bFont(.callout).fontWeight(.semibold).foregroundStyle(BColor.accent)
                    .frame(width: 36, height: 36).background(BColor.background, in: Circle())
                    .accessibilityHidden(true)
                Text(verbatim: recipientName).bFont(.headline).foregroundStyle(BColor.textPrimary).lineLimit(1)
                Spacer(minLength: 0)
            }
            .padding(.leading, BSpacing.xs).padding(.trailing, BSpacing.lg)
            .frame(height: BSize.topBar)
            Rectangle().fill(BColor.separator).frame(height: 0.5)
        }
        .background(BColor.surface)
    }

    private var messages: some View {
        ScrollViewReader { proxy in
            ScrollView {
                let all = model.thread?.messages ?? []
                if all.isEmpty && !model.recipientIsTyping {
                    emptyState
                } else {
                    LazyVStack(spacing: BSpacing.xs) {
                        ForEach(Array(all.enumerated()), id: \.element.id) { index, message in
                            if index == 0 || !Calendar.current.isDate(message.sentAt, inSameDayAs: all[index - 1].sentAt) {
                                dayDivider(message.sentAt)
                            }
                            bubble(message).id(message.id)
                        }
                        // Dots, not a sentence: the widely recognised typing pattern.
                        if model.recipientIsTyping {
                            typingIndicator.id("typing")
                        }
                    }
                    .padding(.horizontal, BSpacing.lg)
                }
            }
            .scrollDismissesKeyboard(.interactively)
            .onChange(of: model.thread?.messages.count) { scrollToEnd(proxy) }
            .onChange(of: model.recipientIsTyping) { scrollToEnd(proxy) }
            .onAppear { scrollToEnd(proxy) }
        }
    }

    /// A blank thread reads as broken, not new — say who it's with and give
    /// the one thing there is to do here.
    private var emptyState: some View {
        VStack(spacing: BSpacing.sm) {
            Text(ActivityFormat.initials(recipientName)).bFont(.title).foregroundStyle(BColor.accent)
                .frame(width: 72, height: 72).background(BColor.surface, in: Circle())
                .accessibilityHidden(true)
            Text("Say hello to \(recipientName)").bFont(.headline).foregroundStyle(BColor.textPrimary)
            Text("Messages and transfers with \(recipientName) show up here.")
                .bFont(.callout).foregroundStyle(BColor.textSecondary).multilineTextAlignment(.center)
        }
        .padding(.horizontal, BSpacing.xl)
        .frame(maxWidth: .infinity, minHeight: 320)
    }

    private func dayDivider(_ date: Date) -> some View {
        Text(ActivityFormat.day(date, locale: locale))
            .bFont(.caption).fontWeight(.semibold).foregroundStyle(BColor.textSecondary)
            .padding(.horizontal, BSpacing.sm).padding(.vertical, BSpacing.xxs)
            .background(BColor.surface, in: Capsule())
            .frame(maxWidth: .infinity)
            .padding(.vertical, BSpacing.xs)
    }

    private func scrollToEnd(_ proxy: ScrollViewProxy) {
        withAnimation { proxy.scrollTo(model.recipientIsTyping ? "typing" : model.thread?.messages.last?.id, anchor: .bottom) }
    }

    private var typingIndicator: some View {
        HStack(spacing: 4) {
            ForEach(0..<3, id: \.self) { _ in
                Circle().fill(BColor.textSecondary).frame(width: 6, height: 6)
            }
        }
        .padding(.horizontal, BSpacing.sm).padding(.vertical, BSpacing.xs)
        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityLabel(Text("Typing"))
    }

    @ViewBuilder private func bubble(_ message: ChatPayMessage) -> some View {
        switch message {
        case .text(let text): textBubble(text)
        case .transferCard(let card): transferBubble(card)
        }
    }

    private func textBubble(_ text: ChatPayText) -> some View {
        HStack(alignment: .bottom, spacing: BSpacing.xs) {
            if !text.isMine { incomingAvatar }
            VStack(alignment: text.isMine ? .trailing : .leading, spacing: 2) {
                Text(verbatim: text.body).bFont(.body)
                    .foregroundStyle(text.isMine ? BColor.onInk : BColor.textPrimary)
                    .padding(.horizontal, BSpacing.sm).padding(.vertical, BSpacing.xs)
                    .background(text.isMine ? BColor.ink : BColor.surface, in: bubbleShape(mine: text.isMine))
                    // A bubble that fills the width reads like an alert, not a message.
                    .frame(maxWidth: 260, alignment: text.isMine ? .trailing : .leading)
                Text(text.sentAt, style: .time)
                    .bFont(.caption).foregroundStyle(BColor.textSecondary)
            }
        }
        .frame(maxWidth: .infinity, alignment: text.isMine ? .trailing : .leading)
        .accessibilityElement(children: .combine)
    }

    /// A small, consistently-placed identity cue next to their messages, so a
    /// long thread is easier to scan at a glance.
    private var incomingAvatar: some View {
        Text(ActivityFormat.initials(recipientName)).bFont(.caption).fontWeight(.semibold).foregroundStyle(BColor.accent)
            .frame(width: 24, height: 24).background(BColor.surface, in: Circle())
            .accessibilityHidden(true)
    }

    /// The corner nearest the sender is squared, the way iMessage/WhatsApp
    /// bubbles read as speech rather than a plain alert box.
    private func bubbleShape(mine: Bool) -> some Shape {
        UnevenRoundedRectangle(topLeadingRadius: mine ? BRadius.md : BRadius.sm, bottomLeadingRadius: BRadius.md, bottomTrailingRadius: BRadius.md, topTrailingRadius: mine ? BRadius.sm : BRadius.md)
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
            .frame(maxWidth: 280, alignment: card.isMine ? .trailing : .leading)
        }
        .buttonStyle(.plain)
        .disabled(transfer == nil)
        .accessibilityElement(children: .combine)
        .frame(maxWidth: .infinity, alignment: card.isMine ? .trailing : .leading)
    }

    /// Its own bar, same convention as the header: a hairline above it marks
    /// where the conversation ends and the controls begin.
    private var composer: some View {
        VStack(spacing: 0) {
            Rectangle().fill(BColor.separator).frame(height: 0.5)
            HStack(alignment: .bottom, spacing: BSpacing.xs) {
                // This is Chat *Pay*: money is one tap away, in the same place a
                // camera or attachment button would sit in an ordinary chat app.
                if let onSend {
                    Button(action: onSend) {
                        Ph(.plus, .bold, size: 20).foregroundStyle(BColor.accent)
                            .frame(width: 36, height: 36).background(BColor.background, in: Circle())
                    }
                    .buttonStyle(.plain).accessibilityLabel(Text("Send money"))
                    .padding(.bottom, 4)
                }
                TextField("Write a message", text: $model.draft, axis: .vertical)
                    .lineLimit(1...4).focused($focused).bFont(.body)
                    .padding(.horizontal, BSpacing.sm).padding(.vertical, BSpacing.xs)
                    .background(BColor.background, in: RoundedRectangle(cornerRadius: BRadius.lg))
                    .overlay(RoundedRectangle(cornerRadius: BRadius.lg).strokeBorder(BColor.separator, lineWidth: 1))
                Button { Task { await model.sendDraft() } } label: {
                    Ph(.paperPlaneTilt, .fill, size: 18).foregroundStyle(BColor.onInk)
                        .frame(width: 36, height: 36)
                        .background(model.canSend ? BColor.ink : BColor.textSecondary.opacity(0.35), in: Circle())
                }
                .disabled(!model.canSend)
                .accessibilityLabel(Text("Send message"))
                .padding(.bottom, 4)
            }
            .padding(.horizontal, BSpacing.md).padding(.vertical, BSpacing.sm)
        }
        .background(BColor.surface)
    }
}
