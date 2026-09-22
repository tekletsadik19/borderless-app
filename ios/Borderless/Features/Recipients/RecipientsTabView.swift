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
    @Environment(\.locale) private var locale

    private var recipients: [Recipient] { send.state.recipients }
    private var loaded: Bool { send.state.recipientsLoaded }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: BSpacing.md) {
                header
                if !loaded {
                    skeleton
                } else if recipients.isEmpty {
                    empty
                } else {
                    VStack(spacing: 0) {
                        ForEach(recipients) { recipient in row(recipient) }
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
