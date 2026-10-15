import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// What is being sent, kept in view while the sender picks who gets it.
struct SendSummaryPill: View {
    let state: SendState
    @Environment(\.locale) private var locale

    var body: some View {
        if let quote = state.lockedQuote ?? state.quote {
            HStack(spacing: BSpacing.xs) {
                Text(verbatim: quote.send.formatted(in: locale)).bFont(.callout, weight: .semibold)
                Ph(.caretRight, .bold, size: 10).foregroundStyle(BColor.textSecondary)
                FlagIcon(regionCode: "ET", size: 16)
                Text(verbatim: quote.receive.formatted(in: locale)).bFont(.callout, weight: .semibold)
            }
            .monospacedDigit()
            .lineLimit(1)
            .fixedSize()
            .foregroundStyle(BColor.textPrimary)
            .padding(.horizontal, BSpacing.sm)
            .frame(minHeight: 32)
            .background(BColor.surface, in: Capsule())
            .accessibilityElement(children: .combine)
        }
    }
}

/// Initials in a ring, the same avatar the Recipients tab uses.
struct RecipientAvatar: View {
    let recipient: Recipient
    var size: CGFloat = 48

    var body: some View {
        Text(verbatim: recipient.initials).bFont(.headline).foregroundStyle(BColor.accent)
            .frame(width: size, height: size).background(BColor.background, in: Circle())
            .overlay(Circle().strokeBorder(BColor.separator, lineWidth: 1))
            .accessibilityHidden(true)
    }
}

struct RecipientsView: View {
    let model: SendViewModel
    @State private var search = ""

    private var query: String { search.trimmingCharacters(in: .whitespacesAndNewlines) }

    /// Most recently sent to first, so the people you pay often are on top.
    private var ordered: [Recipient] {
        let names = model.transfers.map(\.recipientName)
        return model.state.recipients.sorted { (names.firstIndex(of: $0.displayName) ?? .max) < (names.firstIndex(of: $1.displayName) ?? .max) }
    }

    private var filtered: [Recipient] {
        guard !query.isEmpty else { return ordered }
        return ordered.filter { $0.displayName.localizedCaseInsensitiveContains(query) || $0.resolvedName.localizedCaseInsensitiveContains(query) }
    }

    var body: some View {
        let state = model.state
        ScreenScaffold(title: "Who are you sending to?") {
            ScrollView {
                VStack(alignment: .leading, spacing: BSpacing.md) {
                    SendSummaryPill(state: state)
                    if state.isLoadingRecipients {
                        skeleton
                    } else {
                        if state.recipients.count > 4 { searchField }
                        newRecipientRow
                        list(state)
                    }
                    SendFailureBanner(failure: state.failure)
                }
                .padding(.bottom, BSpacing.lg)
            }
            .scrollIndicators(.hidden)
            .scrollDismissesKeyboard(.interactively)
        } footer: {
            Color.clear.frame(height: 1)
        }
    }

    // MARK: Pieces

    private var searchField: some View {
        HStack(spacing: BSpacing.xs) {
            Ph(.magnifyingGlass, .regular, size: 16).foregroundStyle(BColor.textSecondary)
            TextField("Search recipients", text: $search).bFont(.body).submitLabel(.search)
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

    private var newRecipientRow: some View {
        Button { model.send(.addRecipientTapped) } label: {
            HStack(spacing: BSpacing.sm) {
                Ph(.plus, .bold, size: 18).foregroundStyle(BColor.onAccent)
                    .frame(width: 48, height: 48).background(BGradient.accent, in: Circle())
                VStack(alignment: .leading, spacing: 3) {
                    Text("Add new recipient").bFont(.headline).foregroundStyle(BColor.textPrimary)
                    Text("telebirr, M-Pesa, bank and more").bFont(.caption).foregroundStyle(BColor.textSecondary)
                }
                Spacer(minLength: BSpacing.xs)
                Ph(.caretRight, .bold, size: 12).foregroundStyle(BColor.textSecondary.opacity(0.6))
            }
            .padding(.horizontal, BSpacing.sm)
            .frame(minHeight: BSize.row)
            .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    @ViewBuilder
    private func list(_ state: SendState) -> some View {
        if state.recipients.isEmpty {
            Text("No recipients yet. Add the person you're sending to.")
                .bFont(.callout).foregroundStyle(BColor.textSecondary)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
        } else if filtered.isEmpty {
            Text("No one matches \"\(query)\".").bFont(.callout).foregroundStyle(BColor.textSecondary)
                .frame(maxWidth: .infinity).padding(.vertical, BSpacing.lg)
        } else {
            VStack(alignment: .leading, spacing: BSpacing.sm) {
                if query.isEmpty {
                    Text("All recipients").bFont(.callout, weight: .semibold).foregroundStyle(BColor.textSecondary)
                }
                VStack(spacing: 0) {
                    ForEach(filtered) { recipient in
                        row(recipient, busy: state.isBusy && state.selected?.id == recipient.id)
                        if recipient.id != filtered.last?.id {
                            Rectangle().fill(BColor.separator).frame(height: 1).padding(.leading, 68)
                        }
                    }
                }
                .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            }
        }
    }

    private func row(_ recipient: Recipient, busy: Bool) -> some View {
        Button { model.send(.selectRecipient(recipient)) } label: {
            HStack(spacing: BSpacing.sm) {
                RecipientAvatar(recipient: recipient)
                VStack(alignment: .leading, spacing: 3) {
                    Text(verbatim: recipient.displayName).bFont(.headline).foregroundStyle(BColor.textPrimary).lineLimit(1)
                    Text(verbatim: "\(recipient.resolvedName) · \(recipient.maskedAccount)").bFont(.caption)
                        .foregroundStyle(BColor.textSecondary).lineLimit(1)
                }
                Spacer(minLength: BSpacing.xs)
                if busy {
                    ProgressView()
                } else {
                    Ph(.caretRight, .bold, size: 12).foregroundStyle(BColor.textSecondary.opacity(0.6))
                }
            }
            .padding(.horizontal, BSpacing.sm)
            .frame(minHeight: BSize.row)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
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
}

struct AddRecipientView: View {
    let model: SendViewModel
    @FocusState private var focused: Field?
    @Environment(\.autofocusFields) private var autofocus
    private enum Field { case account, name }

    /// Cash pickup has no account to look up, so it can't be added here.
    private var rails: [PayoutRail] { PayoutRail.allCases.filter(\.hasAccountLookup) }

    var body: some View {
        let state = model.state
        let draft = state.draft
        ScreenScaffold(title: "Add recipient", subtitle: "We check the name on the account before you can save it.") {
            ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: BSpacing.lg) {
                    VStack(alignment: .leading, spacing: BSpacing.xs) {
                        Text("Send to").bFont(.callout).foregroundStyle(BColor.textSecondary)
                        LazyVGrid(columns: [GridItem(.adaptive(minimum: 96), spacing: BSpacing.xs)], alignment: .leading, spacing: BSpacing.xs) {
                            ForEach(rails) { rail in railChip(rail, selected: draft.rail == rail) }
                        }
                    }
                    accountField(draft)
                    if let name = draft.resolvedName {
                        verifiedCard(name).id("verified")
                        nicknameField(draft)
                    }
                    SendFailureBanner(failure: state.failure)
                }
                .animation(.easeInOut(duration: 0.2), value: draft.resolvedName)
                .padding(.bottom, BSpacing.lg)
            }
            .scrollIndicators(.hidden)
            .scrollDismissesKeyboard(.interactively)
            // The name is confirmed: bring it into view and ask for the nickname,
            // rather than leaving both hidden behind the number pad.
            .onChange(of: draft.resolvedName) { _, name in
                guard name != nil else { return }
                focused = .name
                withAnimation { proxy.scrollTo("verified", anchor: .top) }
            }
            }
        } footer: {
            PrimaryButton("Save and continue", isLoading: state.isBusy) { model.send(.saveRecipient) }
                .disabled(!draft.canSave)
        }
        .onAppear { focused = autofocus ? .account : nil }
    }

    private func railChip(_ rail: PayoutRail, selected: Bool) -> some View {
        Button { model.send(.railSelected(rail)) } label: {
            Text(verbatim: rail.displayName).bFont(.headline)
                .foregroundStyle(selected ? BColor.onAccent : BColor.textPrimary)
                .lineLimit(1).minimumScaleFactor(0.8)
                .frame(maxWidth: .infinity, minHeight: 44)
                .background(selected ? BColor.accent : BColor.surface, in: Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }

    /// The number, with the lookup result right inside the field so the
    /// sender sees it working without anything jumping around.
    private func accountField(_ draft: SendState.Draft) -> some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Text("Account number").bFont(.callout).foregroundStyle(BColor.textSecondary)
            HStack(spacing: BSpacing.xs) {
                TextField("Account number", text: Binding(get: { draft.reference }, set: { model.send(.referenceChanged($0)) }))
                    .keyboardType(.numberPad)
                    .focused($focused, equals: .account)
                    .bFont(.body)
                    .monospacedDigit()
                switch draft.nameCheck {
                case .checking: ProgressView()
                case .found: Ph(.checkCircle, .fill, size: 22).foregroundStyle(BColor.success)
                case .notFound: Ph(.warningCircle, .bold, size: 20).foregroundStyle(BColor.danger)
                case .idle: EmptyView()
                }
            }
            .padding(.horizontal, BSpacing.md)
            .frame(height: BSize.field)
            .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            .overlay(RoundedRectangle(cornerRadius: BRadius.md).strokeBorder(draft.nameCheck == .notFound ? BColor.danger : .clear, lineWidth: 1.5))
        }
    }

    private func verifiedCard(_ name: String) -> some View {
        HStack(spacing: BSpacing.sm) {
            Ph(.shieldCheck, .regular, size: 24).foregroundStyle(BColor.success)
            VStack(alignment: .leading, spacing: BSpacing.xxs) {
                Text(verbatim: name).bFont(.headline).foregroundStyle(BColor.textPrimary)
                Text("Name on the account").bFont(.caption).foregroundStyle(BColor.textSecondary)
            }
            Spacer()
        }
        .cardStyle()
        .accessibilityElement(children: .combine)
        .transition(.opacity)
    }

    private func nicknameField(_ draft: SendState.Draft) -> some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Text("What do you call them?").bFont(.callout).foregroundStyle(BColor.textSecondary)
            TextField("For example: Mom", text: Binding(get: { draft.displayName }, set: { model.send(.displayNameChanged($0)) }))
                .focused($focused, equals: .name)
                .textInputAutocapitalization(.words)
                .submitLabel(.done)
                .bFont(.body)
                .padding(.horizontal, BSpacing.md)
                .frame(height: BSize.field)
                .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
        }
        .transition(.opacity)
    }
}
