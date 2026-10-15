import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// The Recipients tab (#8): everyone you have saved, add someone new, and
/// send to a person in one tap.
struct RecipientsTabView: View {
    let send: SendViewModel
    @Binding var showsAdd: Bool
    /// Opens Send for this person.
    let onSend: (Recipient) -> Void
    /// Opens a Chat Pay thread with this person (#36).
    let onMessage: (Recipient) -> Void
    /// Opens a family group thread by id (#39).
    var onOpenGroup: (String, String) -> Void = { _, _ in }
    @State private var selected: Recipient?
    @State private var creatingGroup = false
    @State private var threads: [ChatPayThread] = []
    @State private var search = ""
    @Environment(\.locale) private var locale

    private var recipients: [Recipient] { send.state.recipients }
    private var loaded: Bool { send.state.recipientsLoaded }
    private var groups: [ChatPayThread] { threads.filter(\.isGroup) }

    private func thread(for recipient: Recipient) -> ChatPayThread? { threads.first { $0.recipientID == recipient.id } }

    /// Conversations first, the way every messaging app lists them: whoever
    /// you spoke to or sent to most recently is on top, then the rest A to Z.
    private var rows: [Row] {
        let people = recipients.map { Row.person($0, thread(for: $0)) }
        let all = people + groups.map { Row.group($0) }
        let query = search.trimmingCharacters(in: .whitespacesAndNewlines)
        let matching = query.isEmpty ? all : all.filter { $0.matches(query) }
        return matching.sorted { lhs, rhs in
            switch (lhs.lastActivity, rhs.lastActivity) {
            case let (l?, r?): return l > r
            case (_?, nil): return true
            case (nil, _?): return false
            default: return lhs.title.localizedCaseInsensitiveCompare(rhs.title) == .orderedAscending
            }
        }
    }

    private enum Row: Identifiable {
        case person(Recipient, ChatPayThread?)
        case group(ChatPayThread)

        var id: String {
            switch self {
            case .person(let recipient, _): recipient.id
            case .group(let thread): thread.id
            }
        }
        var title: String {
            switch self {
            case .person(let recipient, _): recipient.displayName
            case .group(let thread): thread.displayName
            }
        }
        var lastActivity: Date? {
            switch self {
            case .person(_, let thread): thread?.messages.last?.sentAt
            case .group(let thread): thread.messages.last?.sentAt
            }
        }
        func matches(_ query: String) -> Bool {
            switch self {
            case .person(let recipient, _): recipient.displayName.localizedCaseInsensitiveContains(query) || recipient.resolvedName.localizedCaseInsensitiveContains(query)
            case .group(let thread): thread.displayName.localizedCaseInsensitiveContains(query)
            }
        }
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: BSpacing.lg) {
                header
                if loaded && !recipients.isEmpty {
                    searchField
                    if search.isEmpty { quickSend }
                }
                if !loaded {
                    skeleton
                } else if recipients.isEmpty {
                    empty
                } else if rows.isEmpty {
                    Text("No one matches \"\(search)\".").bFont(.callout).foregroundStyle(BColor.textSecondary)
                        .frame(maxWidth: .infinity).padding(.vertical, BSpacing.lg)
                } else {
                    VStack(spacing: 0) {
                        ForEach(rows) { item in
                            conversationRow(item)
                            if item.id != rows.last?.id { Rectangle().fill(BColor.separator).frame(height: 1).padding(.leading, 76) }
                        }
                    }
                    .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
                }
            }
            .padding(.horizontal, BSpacing.lg)
            .padding(.bottom, BSpacing.xl)
        }
        .scrollIndicators(.hidden)
        .scrollDismissesKeyboard(.interactively)
        .background(BColor.background)
        .refreshable { await send.reloadRecipients(); await loadThreads() }
        .task { await send.loadRecipientsIfNeeded(); await loadThreads() }
        .task { await send.loadHistoryIfNeeded() }
        .sheet(item: $selected) { recipient in
            RecipientDetailView(
                recipient: recipient,
                stats: RecipientStats.summarize(recipient, in: send.transfers),
                onSend: { onSend(recipient) },
                onMessage: { onMessage(recipient) },
                onRename: { name in await rename(recipient, to: name) },
                onDelete: { await delete(recipient) }
            )
        }
        .sheet(isPresented: $creatingGroup) {
            NewGroupSheet(recipients: recipients) { name, ids in
                if let group = try? await send.chatPayClient.createGroup(name: name, participantIDs: ids, key: UUID().uuidString) {
                    await loadThreads()
                    creatingGroup = false
                    onOpenGroup(group.id, group.displayName)
                }
            }
        }
        .sheet(isPresented: $showsAdd) {
            AddRecipientSheet(model: RecipientEditorModel(client: send.recipientsClient, existing: recipients)) { _ in
                showsAdd = false
                Task { await send.reloadRecipients(); await loadThreads() }
            }
        }
    }

    private func loadThreads() async {
        threads = (try? await send.chatPayClient.threads()) ?? []
    }

    private var searchField: some View {
        HStack(spacing: BSpacing.xs) {
            Ph(.magnifyingGlass, .regular, size: 16).foregroundStyle(BColor.textSecondary)
            TextField("Search recipients", text: $search).bFont(.body)
            if !search.isEmpty {
                Button { search = "" } label: {
                    Ph(.x, .bold, size: 12).foregroundStyle(BColor.textSecondary)
                        .frame(width: 28, height: 28).background(BColor.background, in: Circle())
                }
                .buttonStyle(.plain).accessibilityLabel(Text("Clear search"))
            }
        }
        .padding(.horizontal, BSpacing.sm).frame(minHeight: 44)
        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
    }

    /// One tap to send to the people you pay most, ahead of the conversations.
    /// (Tapping a conversation opens the chat; this opens Send.)
    @ViewBuilder private var quickSend: some View {
        let names = send.transfers.map(\.recipientName)
        let people = recipients.filter { names.contains($0.displayName) }.sorted { (names.firstIndex(of: $0.displayName) ?? .max) < (names.firstIndex(of: $1.displayName) ?? .max) }
        if !people.isEmpty {
            VStack(alignment: .leading, spacing: BSpacing.sm) {
                Text("Send again").bFont(.callout, weight: .semibold).foregroundStyle(BColor.textSecondary)
                ScrollView(.horizontal) {
                    HStack(spacing: BSpacing.md) {
                        ForEach(people) { recipient in
                            Button { onSend(recipient) } label: {
                                VStack(spacing: BSpacing.xs) {
                                    avatar(recipient, size: 56)
                                    Text(verbatim: recipient.displayName).bFont(.caption).foregroundStyle(BColor.textPrimary)
                                        .lineLimit(1).frame(width: 64)
                                }
                            }
                            .buttonStyle(.plain)
                            .accessibilityLabel(Text("Send money to \(recipient.displayName)"))
                        }
                    }
                }
                .scrollIndicators(.hidden)
            }
        }
    }

    private var header: some View {
        HStack {
            Text("Recipients").bFont(.largeTitle).foregroundStyle(BColor.textPrimary).accessibilityAddTraits(.isHeader)
            Spacer()
            if recipients.count > 1 {
                Button { creatingGroup = true } label: {
                    Ph(.users, .regular, size: 20).foregroundStyle(BColor.textPrimary)
                        .frame(width: BSize.avatar, height: BSize.avatar)
                        .background(BColor.surface, in: Circle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(Text("New group"))
            }
            Button { showsAdd = true } label: {
                Ph(.plus, .bold, size: 20).foregroundStyle(BColor.onAccent)
                    .frame(width: BSize.avatar, height: BSize.avatar)
                    .background(BGradient.accent, in: Circle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(Text("Add recipient"))
        }
        .padding(.top, BSpacing.xs)
    }

    private func avatar(_ recipient: Recipient, size: CGFloat) -> some View {
        Text(verbatim: ActivityFormat.initials(recipient.displayName)).bFont(.headline).foregroundStyle(BColor.accent)
            .frame(width: size, height: size).background(BColor.background, in: Circle())
            .overlay(Circle().strokeBorder(BColor.separator, lineWidth: 1))
            .accessibilityHidden(true)
    }

    /// A conversation row. Tap opens the chat; a leading swipe sends money, a
    /// trailing swipe shows their details or deletes them; long-press offers the same.
    @ViewBuilder private func conversationRow(_ item: Row) -> some View {
        switch item {
        case .person(let recipient, let thread):
            SwipeableRow(
                leading: [SwipeAction(title: "Send", icon: .paperPlaneTilt, tint: BColor.accent) { onSend(recipient) }],
                trailing: [
                    SwipeAction(title: "Details", icon: .user, tint: BColor.ink) { selected = recipient },
                    SwipeAction(title: "Delete", icon: .x, tint: BColor.danger) { Task { await delete(recipient) } },
                ],
                background: BColor.surface
            ) {
                Button { onMessage(recipient) } label: {
                    rowContent(
                        avatar: AnyView(avatar(recipient, size: 52)),
                        title: recipient.displayName,
                        subtitle: thread.flatMap { $0.messages.isEmpty ? nil : $0.previewText(locale: locale) } ?? "\(recipient.resolvedName) · \(recipient.maskedAccount)",
                        highlight: thread?.needsAnswer == true,
                        time: thread?.messages.last?.sentAt
                    )
                }
                .buttonStyle(.plain)
            }
            .contextMenu {
                Button { onMessage(recipient) } label: { Label { Text("Message") } icon: { Ph(.chatCircleDots, .regular, size: 16) } }
                Button { onSend(recipient) } label: { Label { Text("Send money") } icon: { Ph(.paperPlaneTilt, .regular, size: 16) } }
                Button { selected = recipient } label: { Label { Text("Details") } icon: { Ph(.user, .fill, size: 16) } }
                Button(role: .destructive) { Task { await delete(recipient) } } label: { Label { Text("Delete") } icon: { Ph(.x, .bold, size: 16) } }
            }
            .accessibilityElement(children: .combine)
            .accessibilityHint(Text("Opens the conversation"))
            .accessibilityAction(named: Text("Send money")) { onSend(recipient) }
            .accessibilityAction(named: Text("Details")) { selected = recipient }
            .accessibilityAction(named: Text("Delete")) { Task { await delete(recipient) } }
        case .group(let thread):
            Button { onOpenGroup(thread.id, thread.displayName) } label: {
                rowContent(
                    avatar: AnyView(
                        Ph(.users, .fill, size: 22).foregroundStyle(BColor.accent)
                            .frame(width: 52, height: 52).background(BColor.background, in: Circle())
                            .overlay(Circle().strokeBorder(BColor.separator, lineWidth: 1))
                            .accessibilityHidden(true)
                    ),
                    title: thread.displayName,
                    subtitle: thread.previewText(locale: locale),
                    highlight: thread.needsAnswer,
                    time: thread.messages.last?.sentAt
                )
            }
            .buttonStyle(.plain)
            .accessibilityElement(children: .combine)
        }
    }

    private func rowContent(avatar: AnyView, title: String, subtitle: String, highlight: Bool, time: Date?) -> some View {
        HStack(spacing: BSpacing.sm) {
            avatar
            VStack(alignment: .leading, spacing: 3) {
                Text(verbatim: title).bFont(.headline).foregroundStyle(BColor.textPrimary).lineLimit(1)
                Text(verbatim: subtitle).bFont(.callout, weight: highlight ? .semibold : nil)
                    .foregroundStyle(highlight ? BColor.accent : BColor.textSecondary).lineLimit(1)
            }
            Spacer(minLength: BSpacing.xs)
            VStack(alignment: .trailing, spacing: 6) {
                if let time { Text(ActivityFormat.day(time, locale: locale)).bFont(.caption).foregroundStyle(highlight ? BColor.accent : BColor.textSecondary) }
                if highlight { Circle().fill(BColor.accent).frame(width: 10, height: 10) }
            }
        }
        .padding(.horizontal, BSpacing.sm)
        .frame(minHeight: 72)
        .contentShape(Rectangle())
    }

    private var skeleton: some View {
        VStack(spacing: BSpacing.sm) {
            ForEach(0..<4, id: \.self) { _ in
                HStack(spacing: BSpacing.sm) {
                    SkeletonBlock(height: 48, circle: true)
                    VStack(alignment: .leading, spacing: BSpacing.xs) {
                        SkeletonBlock(width: 120, height: 14, radius: 5)
                        SkeletonBlock(width: 200, height: 10, radius: 4)
                    }
                    Spacer()
                }
                .frame(minHeight: BSize.row)
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text("Loading"))
    }

    private var empty: some View {
        VStack(spacing: BSpacing.sm) {
            RouteIllustration(dotted: BColor.separator, plane: BColor.gold).frame(height: 56)
            Text("No recipients yet").bFont(.headline).foregroundStyle(BColor.textPrimary)
            Text("Save the people you send money to, so next time it takes one tap.")
                .bFont(.callout).foregroundStyle(BColor.textSecondary).multilineTextAlignment(.center)
            PrimaryButton("Add a recipient", icon: .plus) { showsAdd = true }
                .padding(.top, BSpacing.xs)
        }
        .frame(maxWidth: .infinity)
        .padding(.vertical, BSpacing.xl)
    }

    private func rename(_ recipient: Recipient, to name: String) async -> Bool {
        do {
            _ = try await send.recipientsClient.rename(id: recipient.id, displayName: name)
            await send.reloadRecipients()
            return true
        } catch { return false }
    }

    private func delete(_ recipient: Recipient) async -> Bool {
        do {
            try await send.recipientsClient.remove(id: recipient.id)
            await send.reloadRecipients()
            return true
        } catch { return false }
    }
}
