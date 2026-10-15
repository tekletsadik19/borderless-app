import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Every thread (#36): the entry point into Chat Pay. Recipients or family
/// groups with a message or a transfer card sort to the top.
struct ChatPayThreadListView: View {
    @State var model: ChatPayListViewModel
    let onOpen: (ChatPayThread) -> Void
    @Environment(\.dismiss) private var dismiss
    @Environment(\.locale) private var locale
    @State private var creatingGroup = false

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: BSpacing.md) {
                HStack {
                    ScreenHeading("Messages")
                    Spacer()
                    if !model.recipients.isEmpty {
                        Button { creatingGroup = true } label: {
                            Ph(.users, .bold, size: 18).foregroundStyle(BColor.onAccent)
                                .frame(width: BSize.avatar, height: BSize.avatar).background(BGradient.accent, in: Circle())
                        }
                        .buttonStyle(.plain).accessibilityLabel(Text("New group"))
                    }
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
        .sheet(isPresented: $creatingGroup) {
            NewGroupSheet(recipients: model.recipients) { name, participantIDs in
                if let thread = await model.createGroup(name: name, participantIDs: participantIDs) {
                    creatingGroup = false
                    onOpen(thread)
                }
            }
        }
    }

    private func row(_ thread: ChatPayThread) -> some View {
        Button { onOpen(thread) } label: {
            HStack(spacing: BSpacing.sm) {
                Group {
                    if thread.isGroup {
                        Ph(.users, .fill, size: 20).foregroundStyle(BColor.accent)
                    } else {
                        Text(ActivityFormat.initials(thread.displayName)).bFont(.headline).foregroundStyle(BColor.accent)
                    }
                }
                .frame(width: 48, height: 48).background(BColor.surface, in: Circle()).accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 2) {
                    Text(verbatim: thread.displayName).bFont(.headline).foregroundStyle(BColor.textPrimary).lineLimit(1)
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

    private func preview(_ thread: ChatPayThread) -> String { thread.previewText(locale: locale) }
}

extension ChatPayThread {
    /// One line for a conversation row: the latest thing said or done.
    func previewText(locale: Locale) -> String {
        switch messages.last {
        case .text(let m): m.isMine ? String(localized: "You: \(m.body)", locale: locale) : m.body
        case .transferCard: String(localized: "Transfer", locale: locale)
        case .moneyRequest(let r) where r.status == .pending && !r.isMine:
            String(localized: "Asked for \(r.amount.formatted(in: locale))", locale: locale)
        case .moneyRequest: String(localized: "Money request", locale: locale)
        case .billPhoto: String(localized: "Bill photo", locale: locale)
        case .voiceNote: String(localized: "Voice note", locale: locale)
        case nil: String(localized: "No messages yet", locale: locale)
        }
    }

    /// Someone is waiting on you: shown in the accent colour so it stands out in the list.
    var needsAnswer: Bool {
        if case .moneyRequest(let r)? = messages.last { return r.status == .pending && !r.isMine }
        return false
    }
}

/// A family group thread (#39): pick who's in it, name it or not.
struct NewGroupSheet: View {
    let recipients: [Recipient]
    let onCreate: (String?, [String]) async -> Void
    @State private var name = ""
    @State private var selected: Set<String> = []
    @State private var working = false
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading, spacing: BSpacing.md) {
            Text("New group").bFont(.title).foregroundStyle(BColor.textPrimary)
            TextField("Group name (optional)", text: $name).bFont(.body)
                .padding(BSpacing.sm).background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            Text("Members").bFont(.callout, weight: .semibold).foregroundStyle(BColor.textSecondary)
            VStack(spacing: 0) {
                ForEach(recipients) { recipient in
                    Button {
                        if selected.contains(recipient.id) { selected.remove(recipient.id) } else { selected.insert(recipient.id) }
                    } label: {
                        HStack(spacing: BSpacing.sm) {
                            Ph(selected.contains(recipient.id) ? .checkCircle : .plus, selected.contains(recipient.id) ? .fill : .bold, size: 20)
                                .foregroundStyle(selected.contains(recipient.id) ? BColor.success : BColor.textSecondary)
                            Text(verbatim: recipient.displayName).bFont(.body).foregroundStyle(BColor.textPrimary)
                            Spacer(minLength: 0)
                        }
                        .frame(minHeight: 44).contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }
            Spacer(minLength: 0)
            PrimaryButton("Create group") {
                working = true
                Task { await onCreate(name.isEmpty ? nil : name, Array(selected)); dismiss() }
            }
            .disabled(selected.count < 2 || working)
        }
        .padding(BSpacing.lg).background(BColor.background)
    }
}
