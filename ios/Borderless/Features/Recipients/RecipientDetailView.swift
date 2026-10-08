import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// One saved person: who they are on the payout network, when you last sent,
/// and the three things you do with them: send, rename, delete.
struct RecipientDetailView: View {
    let recipient: Recipient
    let stats: RecipientStats
    let onSend: () -> Void
    var onMessage: (() -> Void)?
    let onRename: (String) async -> Bool
    let onDelete: () async -> Bool
    @Environment(\.locale) private var locale
    @Environment(\.dismiss) private var dismiss
    @State private var renaming = false
    @State private var newName = ""
    @State private var confirmsDelete = false
    @State private var isWorking = false
    @State private var failed = false

    var body: some View {
        ScrollView {
            VStack(spacing: BSpacing.lg) {
                HStack {
                    Spacer()
                    Button { dismiss() } label: {
                        Ph(.x, .bold, size: 18).foregroundStyle(BColor.textPrimary)
                            .frame(width: BSize.avatar, height: BSize.avatar).background(BColor.surface, in: Circle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(Text("Close"))
                }
                VStack(spacing: BSpacing.xs) {
                    Text(verbatim: ActivityFormat.initials(recipient.displayName)).bFont(.title).foregroundStyle(BColor.accent)
                        .frame(width: 72, height: 72).background(BColor.surface, in: Circle())
                        .accessibilityHidden(true)
                    Text(verbatim: recipient.displayName).bFont(.largeTitle).foregroundStyle(BColor.textPrimary)
                        .multilineTextAlignment(.center).minimumScaleFactor(0.6)
                    Text(verbatim: recipient.resolvedName).bFont(.callout).foregroundStyle(BColor.textSecondary)
                }
                VStack(spacing: 0) {
                    row("Name on the account", recipient.resolvedName)
                    row("Paid to", recipient.maskedAccount)
                    row("Last sent", lastSentText, last: true)
                }
                .padding(.horizontal, BSpacing.md)
                .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
                if failed {
                    Text("That didn't work. Check your connection and try again.").bFont(.callout).foregroundStyle(BColor.danger)
                }
                VStack(spacing: BSpacing.xs) {
                    PrimaryButton("Send money", icon: .paperPlaneTilt) { dismiss(); onSend() }
                    if let onMessage { PrimaryButton("Message", style: .outline, icon: .chatCircleDots) { dismiss(); onMessage() } }
                    PrimaryButton("Rename", style: .secondary) { newName = recipient.displayName; renaming = true }
                    Button { confirmsDelete = true } label: {
                        Text("Delete recipient").bFont(.headline).foregroundStyle(BColor.danger)
                            .frame(maxWidth: .infinity, minHeight: BSize.button)
                    }
                    .buttonStyle(.plain)
                    .disabled(isWorking)
                }
            }
            .padding(BSpacing.lg)
        }
        .scrollIndicators(.hidden)
        .background(BColor.background)
        .onscreenRecipient(recipient.id)
        .alert("Rename", isPresented: $renaming) {
            TextField("Name", text: $newName)
            Button("Save") { rename() }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("What do you call them?")
        }
        .confirmationDialog("Delete \(recipient.displayName)?", isPresented: $confirmsDelete, titleVisibility: .visible) {
            Button("Delete recipient", role: .destructive) { delete() }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("Your past transfers and receipts are kept.")
        }
    }

    private var lastSentText: String {
        guard let last = stats.last else { return String(localized: "Not yet", locale: locale) }
        return "\(last.send.compact(in: locale)) · \(ActivityFormat.day(last.createdAt, locale: locale))"
    }

    private func row(_ title: LocalizedStringKey, _ value: String, last: Bool = false) -> some View {
        VStack(spacing: 0) {
            HStack {
                Text(title).bFont(.callout).foregroundStyle(BColor.textSecondary)
                Spacer(minLength: BSpacing.sm)
                Text(verbatim: value).bFont(.callout).foregroundStyle(BColor.textPrimary).multilineTextAlignment(.trailing)
            }
            .frame(minHeight: 48)
            if !last { Rectangle().fill(BColor.separator).frame(height: 1) }
        }
        .accessibilityElement(children: .combine)
    }

    private func rename() {
        let name = newName.trimmingCharacters(in: .whitespaces)
        guard !name.isEmpty, name != recipient.displayName else { return }
        isWorking = true
        Task {
            let ok = await onRename(String(name.prefix(RecipientEditorModel.maximumNameLength)))
            isWorking = false
            failed = !ok
            if ok { dismiss() }
        }
    }

    private func delete() {
        isWorking = true
        Task {
            let ok = await onDelete()
            isWorking = false
            failed = !ok
            if ok { dismiss() }
        }
    }
}
