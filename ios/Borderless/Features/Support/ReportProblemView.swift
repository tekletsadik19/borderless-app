import BorderlessNetworking
import BorderlessUI
import PhotosUI
import SwiftUI

extension ProblemCategory {
    var title: LocalizedStringKey {
        switch self {
        case .moneyNotReceived: "Money not received"
        case .wrongAmount: "Wrong amount"
        case .unauthorised: "Unauthorised transfer"
        case .appBug: "App problem"
        case .other: "Something else"
        }
    }
}

/// Report a problem: category, optional transfer, description, optional
/// screenshot (a flag only in the demo build), then a confirmation.
struct ReportProblemView: View {
    @State var model: ReportProblemViewModel
    let transfers: [Transfer]
    @Environment(\.dismiss) private var dismiss
    @Environment(\.locale) private var locale
    @State private var photo: PhotosPickerItem?

    init(transfers: [Transfer], prefill: Transfer? = nil, model: ReportProblemViewModel? = nil) {
        self.transfers = transfers
        _model = State(initialValue: model ?? ReportProblemViewModel(transferID: prefill?.id))
    }

    private var state: ReportProblemState { model.state }

    var body: some View {
        NavigationStack {
            Group {
                if let reference = state.reference { confirmation(reference) } else { form }
            }
            .background(BColor.background)
            .navigationTitle("Report a problem")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Close") { dismiss() } }
            }
        }
    }

    private var form: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: BSpacing.lg) {
                VStack(alignment: .leading, spacing: BSpacing.sm) {
                    label("What went wrong?")
                    ForEach(ProblemCategory.allCases) { category in
                        Button { model.send(.selectCategory(category)) } label: {
                            HStack {
                                Text(category.title).bFont(.body).foregroundStyle(BColor.textPrimary)
                                    .multilineTextAlignment(.leading)
                                Spacer()
                                if state.category == category { Ph(.checkCircle, .fill, size: 22).foregroundStyle(BColor.accent) }
                            }
                            .frame(minHeight: 44).padding(.horizontal, BSpacing.md)
                            .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
                        }
                        .buttonStyle(.plain)
                        .accessibilityAddTraits(state.category == category ? .isSelected : [])
                    }
                }
                if !transfers.isEmpty {
                    VStack(alignment: .leading, spacing: BSpacing.sm) {
                        label("Which transfer? (optional)")
                        Picker("Transfer", selection: Binding(get: { state.transferID }, set: { model.send(.selectTransfer($0)) })) {
                            Text("Not about a transfer").tag(String?.none)
                            ForEach(transfers.prefix(10)) { t in
                                Text("\(t.recipientName), \(t.send.compact(in: locale))").tag(String?.some(t.id))
                            }
                        }
                        .pickerStyle(.menu).tint(BColor.accent)
                        .frame(maxWidth: .infinity, alignment: .leading).frame(minHeight: 44)
                        .padding(.horizontal, BSpacing.md)
                        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
                    }
                }
                VStack(alignment: .leading, spacing: BSpacing.sm) {
                    label("Tell us what happened")
                    TextEditor(text: Binding(get: { state.description }, set: { model.send(.setDescription($0)) }))
                        .bFont(.body).frame(minHeight: 120).scrollContentBackground(.hidden)
                        .padding(BSpacing.sm)
                        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
                        .accessibilityLabel("Description")
                    Text("At least \(ReportProblemState.minLength) characters. Do not include passcodes or ID documents.")
                        .bFont(.caption).foregroundStyle(state.description.isEmpty || state.isDescriptionValid ? BColor.textSecondary : BColor.danger)
                }
                PhotosPicker(selection: $photo, matching: .screenshots) {
                    HStack {
                        Ph(.camera, .regular, size: 20)
                        Text(state.hasAttachment ? "Screenshot attached" : "Attach a screenshot (optional)").bFont(.body)
                        Spacer()
                    }
                    .foregroundStyle(BColor.accent).frame(minHeight: 44)
                }
                .onChange(of: photo) { _, item in model.send(.setAttachment(item != nil)) }
                if state.failed {
                    Text("We could not send your report. Check your connection and try again.")
                        .bFont(.callout).foregroundStyle(BColor.danger)
                }
                PrimaryButton(state.failed ? "Try again" : "Send report", isLoading: state.isSubmitting) {
                    Task { await model.submit() }
                }
                .disabled(!state.canSubmit)
            }
            .padding(BSpacing.lg)
        }
    }

    private func confirmation(_ reference: String) -> some View {
        ScrollView {
            VStack(alignment: .leading, spacing: BSpacing.lg) {
                Ph(.checkCircle, .fill, size: 48).foregroundStyle(BColor.success).accessibilityHidden(true)
                Text("We got your report").bFont(.title).foregroundStyle(BColor.textPrimary)
                VStack(alignment: .leading, spacing: BSpacing.xs) {
                    Text("Your reference").bFont(.caption).foregroundStyle(BColor.textSecondary)
                    Text(reference).bFont(.title).foregroundStyle(BColor.textPrimary).textSelection(.enabled)
                }
                .frame(maxWidth: .infinity, alignment: .leading).cardStyle()
                .accessibilityElement(children: .combine)
                VStack(alignment: .leading, spacing: BSpacing.sm) {
                    Text("What happens next").bFont(.headline).foregroundStyle(BColor.textPrimary)
                    Text("A person from our support team replies to you here in the app, usually within one working day. Quote your reference if you contact us.")
                        .bFont(.body).foregroundStyle(BColor.textSecondary)
                }
                PrimaryButton("Done") { dismiss() }
            }
            .padding(BSpacing.lg)
        }
    }

    private func label(_ text: LocalizedStringKey) -> some View {
        Text(text).bFont(.callout).fontWeight(.semibold).foregroundStyle(BColor.textSecondary)
            .accessibilityAddTraits(.isHeader)
    }
}
