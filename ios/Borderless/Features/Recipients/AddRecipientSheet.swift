import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Add a saved recipient from the Recipients tab (feature #6, #7).
struct AddRecipientSheet: View {
    let model: RecipientEditorModel
    let onSaved: (Recipient) -> Void
    @Environment(\.dismiss) private var dismiss
    @FocusState private var focused: Field?
    private enum Field { case account, name }

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Button { dismiss() } label: {
                    Ph(.x, .bold, size: 20).foregroundStyle(BColor.textPrimary)
                        .frame(width: 44, height: 44).contentShape(Rectangle())
                }
                .accessibilityLabel(Text("Close"))
                Spacer()
            }
            .padding(.leading, ScreenScaffold<EmptyView, EmptyView>.horizontalMargin - 16)
            .frame(height: BSize.topBar)
            ScreenScaffold(title: "Add recipient", subtitle: "We check the name on the account before you can save it.") {
                ScrollView {
                    VStack(alignment: .leading, spacing: BSpacing.md) {
                        railPicker
                        if model.rail == .cashPickup {
                            pickupLocationPicker
                            pickupNameField
                        } else {
                            accountField
                        }
                        nameCheck
                        if model.resolvedName != nil { nicknameField }
                        failure
                    }
                }
                .scrollDismissesKeyboard(.interactively)
            } footer: {
                PrimaryButton("Save recipient", isLoading: model.isSaving) {
                    Task {
                        await model.settle()
                        if let saved = await model.save() { onSaved(saved) }
                    }
                }
                .disabled(!model.canSave)
            }
        }
        .background(BColor.background.ignoresSafeArea())
        .onAppear { focused = .account }
    }

    private var railPicker: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: BSpacing.xs) {
                ForEach(PayoutRail.allCases) { rail in
                    let selected = model.rail == rail
                    Button { model.selectRail(rail) } label: {
                        Text(verbatim: rail.displayName).bFont(.headline)
                            .foregroundStyle(selected ? BColor.onAccent : BColor.textPrimary)
                            .padding(.horizontal, BSpacing.md)
                            .frame(minHeight: 44)
                            .background(selected ? BColor.accent : BColor.surface, in: Capsule())
                    }
                    .buttonStyle(.plain)
                    .accessibilityAddTraits(selected ? .isSelected : [])
                }
            }
        }
    }

    private var pickupLocationPicker: some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Text("Pickup location").bFont(.callout).foregroundStyle(BColor.textSecondary)
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: BSpacing.xs) {
                    ForEach(CashPickupLocation.allCases) { location in
                        let selected = model.pickupLocation == location
                        Button { model.selectPickupLocation(location) } label: {
                            Text(location.displayName).bFont(.headline)
                                .foregroundStyle(selected ? BColor.onAccent : BColor.textPrimary)
                                .padding(.horizontal, BSpacing.md)
                                .frame(minHeight: 44)
                                .background(selected ? BColor.accent : BColor.surface, in: Capsule())
                        }
                        .buttonStyle(.plain)
                        .accessibilityAddTraits(selected ? .isSelected : [])
                    }
                }
            }
        }
    }

    private var pickupNameField: some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Text("Recipient's full name, as shown on their ID").bFont(.callout).foregroundStyle(BColor.textSecondary)
            TextField("Full name", text: Binding(get: { model.pickupRecipientName }, set: { model.pickupRecipientName = $0 }))
                .textInputAutocapitalization(.words)
                .focused($focused, equals: .account)
                .bFont(.body)
                .padding(.horizontal, BSpacing.md)
                .frame(height: BSize.field)
                .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
        }
    }

    private var accountField: some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Text("Account number").bFont(.callout).foregroundStyle(BColor.textSecondary)
            TextField("Account number", text: Binding(get: { model.reference }, set: { model.setReference($0) }))
                .keyboardType(.numberPad)
                .focused($focused, equals: .account)
                .bFont(.body).monospacedDigit()
                .padding(.horizontal, BSpacing.md)
                .frame(height: BSize.field)
                .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
        }
    }

    @ViewBuilder private var nameCheck: some View {
        switch model.nameCheck {
        case .idle: EmptyView()
        case .checking:
            HStack(spacing: BSpacing.xs) {
                ProgressView()
                Text("Checking…").bFont(.callout).foregroundStyle(BColor.textSecondary)
            }
        case .found(let name):
            HStack(spacing: BSpacing.sm) {
                Ph(.checkCircle, .fill, size: 26).foregroundStyle(BColor.success)
                VStack(alignment: .leading, spacing: BSpacing.xxs) {
                    Text(verbatim: name).bFont(.headline).foregroundStyle(BColor.textPrimary)
                    Text(model.rail == .cashPickup ? "They'll show ID with this name" : "Name on the account")
                        .bFont(.caption).foregroundStyle(BColor.textSecondary)
                }
                Spacer()
            }
            .cardStyle()
            .accessibilityElement(children: .combine)
        case .notFound:
            note("We couldn't find that account. Check the number and the provider.")
        case .failed:
            note("We couldn't check that account. Check your connection and try again.")
        }
    }

    private var nicknameField: some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Text("What do you call them?").bFont(.callout).foregroundStyle(BColor.textSecondary)
            TextField("For example: Mom", text: Binding(get: { model.displayName }, set: { model.displayName = $0 }))
                .focused($focused, equals: .name)
                .bFont(.body)
                .padding(.horizontal, BSpacing.md)
                .frame(height: BSize.field)
                .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
        }
    }

    @ViewBuilder private var failure: some View {
        switch model.failure {
        case nil: EmptyView()
        case .network: note("Something went wrong. Check your connection and try again.")
        case .nameChanged: note("The name on the account changed. Check the details and try again.")
        case .duplicate(let name): note("You've already saved this account as \(name).")
        }
    }

    private func note(_ text: LocalizedStringKey) -> some View {
        Text(text).bFont(.callout).foregroundStyle(BColor.danger).fixedSize(horizontal: false, vertical: true)
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityAddTraits(.updatesFrequently)
    }
}
