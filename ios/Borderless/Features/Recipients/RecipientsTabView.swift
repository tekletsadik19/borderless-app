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
    @State private var selected: Recipient?
    @State private var showsMessages = false
    @State private var search = ""
    @Environment(\.locale) private var locale

    private var recipients: [Recipient] { send.state.recipients }
    private var loaded: Bool { send.state.recipientsLoaded }
    private var filtered: [Recipient] {
        let query = search.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !query.isEmpty else { return recipients }
        return recipients.filter { $0.displayName.localizedCaseInsensitiveContains(query) || $0.resolvedName.localizedCaseInsensitiveContains(query) }
    }

    /// Plain rows, no separators of our own: a `List` is what makes swipe
    /// actions (send / delete) work, the pattern every contacts app uses.
    var body: some View {
        List {
            Section {
                header
                if loaded && !recipients.isEmpty { searchField }
            }
            .listRowInsets(EdgeInsets())
            .listRowSeparator(.hidden)
            .listRowBackground(Color.clear)

            if !loaded {
                skeletonRows
            } else if recipients.isEmpty {
                emptyRow
            } else if filtered.isEmpty {
                Text("No one matches \"\(search)\".").bFont(.callout).foregroundStyle(BColor.textSecondary)
                    .frame(maxWidth: .infinity).padding(.vertical, BSpacing.lg)
                    .listRowInsets(EdgeInsets()).listRowSeparator(.hidden).listRowBackground(Color.clear)
            } else {
                ForEach(filtered) { recipient in
                    row(recipient)
                        .listRowInsets(EdgeInsets(top: 0, leading: 0, bottom: 0, trailing: 0))
                        .listRowSeparator(.hidden)
                        .listRowBackground(Color.clear)
                }
            }
        }
        .listStyle(.plain)
        .scrollContentBackground(.hidden)
        .padding(.horizontal, BSpacing.lg)
        .scrollIndicators(.hidden)
        .background(BColor.background)
        .refreshable { await send.reloadRecipients() }
        .task { await send.loadRecipientsIfNeeded() }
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
            ChatPayThreadListView(model: ChatPayListViewModel(client: send.chatPayClient)) { thread in
                showsMessages = false
                if let recipient = recipients.first(where: { $0.id == thread.recipientID }) { onMessage(recipient) }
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

    private func row(_ recipient: Recipient) -> some View {
        VStack(spacing: 0) {
        HStack(spacing: BSpacing.xs) {
            Button { selected = recipient } label: {
                HStack(spacing: BSpacing.sm) {
                    Text(verbatim: ActivityFormat.initials(recipient.displayName)).bFont(.headline).foregroundStyle(BColor.accent)
                        .frame(width: 48, height: 48).background(BColor.surface, in: Circle())
                        .accessibilityHidden(true)
                    VStack(alignment: .leading, spacing: 3) {
                        Text(verbatim: recipient.displayName).bFont(.headline).foregroundStyle(BColor.textPrimary).lineLimit(1)
                        Text(verbatim: "\(recipient.resolvedName) · \(recipient.maskedAccount)").bFont(.caption)
                            .foregroundStyle(BColor.textSecondary).lineLimit(1)
                    }
                }
                .frame(minHeight: BSize.row)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityElement(children: .combine)
            .accessibilityHint(Text("Shows options for this recipient"))
            // One tap, right on the row: messaging shouldn't be hidden behind another screen.
            Button { onMessage(recipient) } label: {
                Ph(.chatCircleDots, .regular, size: 20).foregroundStyle(BColor.accent)
                    .frame(width: 44, height: 44).background(BColor.surface, in: Circle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(Text("Message \(recipient.displayName)"))
        }
        .swipeActions(edge: .trailing) {
            Button(role: .destructive) { Task { await delete(recipient) } } label: { Label { Text("Delete") } icon: { Ph(.x, .bold, size: 16) } }
        }
        .swipeActions(edge: .leading) {
            Button { onSend(recipient) } label: { Label { Text("Send") } icon: { Ph(.paperPlaneTilt, .bold, size: 16) } }
                .tint(BColor.accent)
        }
        if recipient.id != filtered.last?.id {
            Rectangle().fill(BColor.separator).frame(height: 1).padding(.leading, 60)
        }
        }
    }

    private var skeletonRows: some View {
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
            .listRowInsets(EdgeInsets()).listRowSeparator(.hidden).listRowBackground(Color.clear)
        }
        .accessibilityHidden(true)
    }

    private var emptyRow: some View {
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
        .listRowInsets(EdgeInsets()).listRowSeparator(.hidden).listRowBackground(Color.clear)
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
