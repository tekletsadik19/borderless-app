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
    @State private var showsMessages = false
    @State private var search = ""
    @Environment(\.locale) private var locale

    private var recipients: [Recipient] { send.state.recipients }
    private var loaded: Bool { send.state.recipientsLoaded }
    /// Most recently sent to first, same ordering Home's "Send again" uses.
    private var recent: [Recipient] {
        let names = send.transfers.map(\.recipientName)
        return recipients.sorted { (names.firstIndex(of: $0.displayName) ?? .max) < (names.firstIndex(of: $1.displayName) ?? .max) }
    }
    private var filtered: [Recipient] {
        let query = search.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !query.isEmpty else { return recipients }
        return recipients.filter { $0.displayName.localizedCaseInsensitiveContains(query) || $0.resolvedName.localizedCaseInsensitiveContains(query) }
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: BSpacing.lg) {
                header
                if loaded && !recipients.isEmpty {
                    searchField
                    if search.isEmpty { recentStrip }
                }
                if !loaded {
                    skeleton
                } else if recipients.isEmpty {
                    empty
                } else if filtered.isEmpty {
                    Text("No one matches \"\(search)\".").bFont(.callout).foregroundStyle(BColor.textSecondary)
                        .frame(maxWidth: .infinity).padding(.vertical, BSpacing.lg)
                } else {
                    VStack(alignment: .leading, spacing: BSpacing.sm) {
                        if search.isEmpty {
                            Text("All recipients").bFont(.callout, weight: .semibold).foregroundStyle(BColor.textSecondary)
                        }
                        VStack(spacing: 0) {
                            ForEach(filtered) { recipient in
                                row(recipient)
                                if recipient.id != filtered.last?.id { Rectangle().fill(BColor.separator).frame(height: 1).padding(.leading, 68) }
                            }
                        }
                        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
                    }
                }
            }
            .padding(.horizontal, BSpacing.lg)
            .padding(.bottom, BSpacing.xl)
        }
        .scrollIndicators(.hidden)
        .background(BColor.background)
        .refreshable { await send.reloadRecipients() }
        .task { await send.loadRecipientsIfNeeded() }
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
        .fullScreenCover(isPresented: $showsMessages) {
            ChatPayThreadListView(model: ChatPayListViewModel(client: send.chatPayClient, recipients: recipients)) { thread in
                showsMessages = false
                if thread.isGroup {
                    onOpenGroup(thread.id, thread.displayName)
                } else if let recipient = recipients.first(where: { $0.id == thread.recipientID }) {
                    onMessage(recipient)
                }
            }
        }
        .sheet(isPresented: $showsAdd) {
            AddRecipientSheet(model: RecipientEditorModel(client: send.recipientsClient, existing: recipients)) { _ in
                showsAdd = false
                Task { await send.reloadRecipients() }
            }
        }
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

    /// A fast path to the people already sent to, ahead of the full list —
    /// the same pattern Home uses for "Send again".
    @ViewBuilder private var recentStrip: some View {
        if !send.transfers.isEmpty {
            ScrollView(.horizontal) {
                HStack(spacing: BSpacing.md) {
                    ForEach(recent) { recipient in
                        Button { onSend(recipient) } label: {
                            VStack(spacing: BSpacing.xs) {
                                avatar(recipient, size: 56)
                                Text(verbatim: recipient.displayName).bFont(.caption).foregroundStyle(BColor.textPrimary)
                                    .lineLimit(1).frame(width: 64)
                            }
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
            .scrollIndicators(.hidden)
        }
    }

    private var header: some View {
        HStack {
            Text("Recipients").bFont(.largeTitle).foregroundStyle(BColor.textPrimary).accessibilityAddTraits(.isHeader)
            Spacer()
            Button { showsMessages = true } label: {
                Ph(.chatCircleDots, .regular, size: 20).foregroundStyle(BColor.textPrimary)
                    .frame(width: BSize.avatar, height: BSize.avatar)
                    .background(BColor.surface, in: Circle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(Text("Messages"))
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

    /// One tap opens the person's options; a leading swipe sends, a trailing
    /// swipe messages or deletes. No button crowds the row itself, so the
    /// tap target and the swipe gesture never compete.
    private func row(_ recipient: Recipient) -> some View {
        SwipeableRow(
            leading: [SwipeAction(title: "Send", icon: .paperPlaneTilt, tint: BColor.accent) { onSend(recipient) }],
            trailing: [
                SwipeAction(title: "Message", icon: .chatCircleDots, tint: BColor.ink) { onMessage(recipient) },
                SwipeAction(title: "Delete", icon: .x, tint: BColor.danger) { Task { await delete(recipient) } },
            ],
            background: BColor.surface
        ) {
            Button { selected = recipient } label: {
                HStack(spacing: BSpacing.sm) {
                    avatar(recipient, size: 48)
                    VStack(alignment: .leading, spacing: 3) {
                        Text(verbatim: recipient.displayName).bFont(.headline).foregroundStyle(BColor.textPrimary).lineLimit(1)
                        Text(verbatim: "\(recipient.resolvedName) · \(recipient.maskedAccount)").bFont(.caption)
                            .foregroundStyle(BColor.textSecondary).lineLimit(1)
                    }
                    Spacer(minLength: BSpacing.xs)
                    Ph(.caretRight, .bold, size: 12).foregroundStyle(BColor.textSecondary.opacity(0.6))
                }
                .padding(.horizontal, BSpacing.sm)
                .frame(minHeight: BSize.row)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
        }
        .accessibilityElement(children: .combine)
        .accessibilityHint(Text("Shows options for this recipient"))
        .accessibilityAction(named: Text("Send money")) { onSend(recipient) }
        .accessibilityAction(named: Text("Message")) { onMessage(recipient) }
        .accessibilityAction(named: Text("Delete")) { Task { await delete(recipient) } }
    }

    private var skeleton: some View {
        VStack(spacing: BSpacing.sm) {
            ForEach(0..<3, id: \.self) { _ in
                HStack(spacing: BSpacing.sm) {
                    Circle().fill(BColor.surface).frame(width: 48, height: 48)
                    VStack(alignment: .leading, spacing: BSpacing.xs) {
                        RoundedRectangle(cornerRadius: 4).fill(BColor.surface).frame(width: 120, height: 14)
                        RoundedRectangle(cornerRadius: 4).fill(BColor.surface).frame(width: 200, height: 10)
                    }
                    Spacer()
                }
                .frame(minHeight: BSize.row)
            }
        }
        .accessibilityHidden(true)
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
