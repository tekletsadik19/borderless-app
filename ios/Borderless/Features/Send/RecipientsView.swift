import BorderlessNetworking
import BorderlessUI
import SwiftUI

struct RecipientsView: View {
    let model: SendViewModel

    var body: some View {
        let state = model.state
        ScreenScaffold(title: "Who are you sending to?") {
            VStack(alignment: .leading, spacing: 0) {
                if state.isLoadingRecipients {
                    ProgressView().frame(maxWidth: .infinity, minHeight: 120)
                } else {
                    ForEach(state.recipients) { recipient in
                        Button { model.send(.selectRecipient(recipient)) } label: { row(recipient) }
                            .buttonStyle(.plain)
                        Divider().overlay(BColor.separator)
                    }
                    Button { model.send(.addRecipientTapped) } label: { addRow }
                        .buttonStyle(.plain)
                    if state.recipients.isEmpty {
                        Text("No recipients yet. Add the person you're sending to.")
                            .bFont(.callout)
                            .foregroundStyle(BColor.textSecondary)
                            .fixedSize(horizontal: false, vertical: true)
                            .padding(.top, BSpacing.sm)
                    }
                }
                SendFailureBanner(failure: state.failure).padding(.top, BSpacing.sm)
            }
            .overlay { if state.isBusy { ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity).background(BColor.background.opacity(0.6)) } }
        }
    }

    private func row(_ recipient: Recipient) -> some View {
        HStack(spacing: BSpacing.sm) {
            avatar(recipient.initials)
            VStack(alignment: .leading, spacing: BSpacing.xxs) {
                Text(recipient.displayName).bFont(.headline).foregroundStyle(BColor.textPrimary)
                Text(recipient.maskedAccount).bFont(.callout).foregroundStyle(BColor.textSecondary)
            }
            Spacer()
            Image(systemName: "chevron.forward").font(.system(size: 14, weight: .semibold)).foregroundStyle(BColor.textSecondary)
        }
        .frame(minHeight: BSize.row)
        .contentShape(Rectangle())
    }

    private var addRow: some View {
        HStack(spacing: BSpacing.sm) {
            Circle().fill(BColor.ink).frame(width: BSize.avatar, height: BSize.avatar)
                .overlay(Image(systemName: "plus").font(.system(size: 18, weight: .semibold)).foregroundStyle(BColor.onInk))
            Text("Add new recipient").bFont(.headline).foregroundStyle(BColor.textPrimary)
            Spacer()
        }
        .frame(minHeight: BSize.row)
        .contentShape(Rectangle())
    }

    private func avatar(_ initials: String) -> some View {
        Circle().fill(BColor.surface).frame(width: BSize.avatar, height: BSize.avatar)
            .overlay(Text(initials).font(.system(size: 16, weight: .semibold)).foregroundStyle(BColor.textPrimary))
    }
}

struct AddRecipientView: View {
    let model: SendViewModel
    @FocusState private var focused: Field?
    @Environment(\.autofocusFields) private var autofocus
    private enum Field { case account, name }

    var body: some View {
        let state = model.state
        let draft = state.draft
        ScreenScaffold(title: "Add recipient") {
            ScrollView {
                VStack(alignment: .leading, spacing: BSpacing.md) {
                    ScrollView(.horizontal, showsIndicators: false) {
                        HStack(spacing: BSpacing.xs) {
                            ForEach(PayoutRail.allCases) { rail in
                                Button { model.send(.railSelected(rail)) } label: {
                                    Text(rail.displayName)
                                        .bFont(.headline)
                                        .foregroundStyle(draft.rail == rail ? BColor.onInk : BColor.textPrimary)
                                        .padding(.horizontal, BSpacing.md)
                                        .frame(minHeight: 44)
                                        .background(draft.rail == rail ? BColor.ink : BColor.surface, in: Capsule())
                                }
                                .buttonStyle(.plain)
                                .accessibilityAddTraits(draft.rail == rail ? .isSelected : [])
                            }
                        }
                    }
                    field("Account number", text: Binding(get: { draft.reference }, set: { model.send(.referenceChanged($0)) }), keyboard: .numberPad, tag: .account)
                    nameCheck(draft)
                    if draft.resolvedName != nil {
                        field("What do you call them?", placeholder: "For example: Mom", text: Binding(get: { draft.displayName }, set: { model.send(.displayNameChanged($0)) }), keyboard: .default, tag: .name)
                    }
                    SendFailureBanner(failure: state.failure)
                }
            }
            .scrollDismissesKeyboard(.interactively)
        } footer: {
            PrimaryButton("Save and continue", isLoading: state.isBusy) { model.send(.saveRecipient) }
                .disabled(!draft.canSave)
        }
        .onAppear { focused = autofocus ? .account : nil }
    }

    @ViewBuilder
    private func nameCheck(_ draft: SendState.Draft) -> some View {
        switch draft.nameCheck {
        case .idle, .notFound: EmptyView()
        case .checking:
            HStack(spacing: BSpacing.xs) {
                ProgressView()
                Text("Checking…").bFont(.callout).foregroundStyle(BColor.textSecondary)
            }
        case .found(let name):
            HStack(spacing: BSpacing.sm) {
                Image(systemName: "checkmark.circle.fill").font(.system(size: 24)).foregroundStyle(BColor.accent)
                VStack(alignment: .leading, spacing: BSpacing.xxs) {
                    Text(name).bFont(.headline).foregroundStyle(BColor.textPrimary)
                    Text("Name on the account").bFont(.caption).foregroundStyle(BColor.textSecondary)
                }
                Spacer()
            }
            .cardStyle()
        }
    }

    private func field(_ title: LocalizedStringKey, placeholder: LocalizedStringKey? = nil, text: Binding<String>, keyboard: UIKeyboardType, tag: Field) -> some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Text(title).bFont(.callout).foregroundStyle(BColor.textSecondary)
            TextField(placeholder ?? title, text: text)
                .keyboardType(keyboard)
                .focused($focused, equals: tag)
                .bFont(.body)
                .monospacedDigit()
                .padding(.horizontal, BSpacing.md)
                .frame(height: BSize.field)
                .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
        }
    }
}
