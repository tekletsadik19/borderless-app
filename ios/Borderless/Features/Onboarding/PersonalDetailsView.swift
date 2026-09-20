import BorderlessNetworking
import BorderlessUI
import SwiftUI

struct PersonalDetailsView: View {
    let model: OnboardingViewModel
    @FocusState private var focused: Field?
    @State private var showsCountries = false
    @Environment(\.autofocusFields) private var autofocus
    private enum Field { case first, last, date }

    var body: some View {
        let state = model.state
        let draft = state.draft
        let now = Date()
        ScreenScaffold(title: nil) {
            ScrollView {
                VStack(alignment: .leading, spacing: BSpacing.md) {
                    ScreenHeading("Tell us about you", subtitle: "Use your name exactly as it appears on your ID.")
                        .padding(.bottom, BSpacing.xs)
                    field("First name", text: bind(\.firstName), tag: .first, content: .givenName)
                    field("Last name", text: bind(\.lastName), tag: .last, content: .familyName)

                    VStack(alignment: .leading, spacing: BSpacing.xs) {
                        // Same pattern as the code boxes: an invisible field owns the raw
                        // digits, a visible label shows them formatted. Rewriting a live
                        // text field while typing races with keystrokes and drops digits.
                        ZStack(alignment: .leading) {
                            Text(draft.dateText.isEmpty ? "DD/MM/YYYY" : draft.dateText)
                                .bFont(.body)
                                .monospacedDigit()
                                .foregroundStyle(draft.dateText.isEmpty ? BColor.textSecondary.opacity(0.6) : BColor.textPrimary)
                                .padding(.horizontal, BSpacing.md)
                                .accessibilityHidden(true)
                            TextField("", text: Binding(
                                get: { draft.day + draft.month + draft.year },
                                set: { value in
                                    var next = model.state.draft
                                    next.dateText = value
                                    model.send(.detailsEdited(next))
                                }
                            ))
                            .keyboardType(.numberPad)
                            .focused($focused, equals: .date)
                            .foregroundStyle(.clear)
                            .tint(.clear)
                            .opacity(0.02)
                            .padding(.horizontal, BSpacing.md)
                            .accessibilityLabel(Text("Date of birth"))
                        }
                        .frame(height: BSize.field)
                        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
                        .overlay(RoundedRectangle(cornerRadius: BRadius.md).strokeBorder(focused == .date ? BColor.ink : Color.clear, lineWidth: 2))
                        .contentShape(Rectangle())
                        .onTapGesture { focused = .date }
                        dateProblem(draft.dateProblem(now: now))
                    }

                    VStack(alignment: .leading, spacing: BSpacing.xs) {
                        Button { showsCountries = true } label: {
                            HStack(spacing: BSpacing.sm) {
                                FlagIcon(regionCode: draft.country.regionCode, size: 28)
                                Text(draft.country.localizedName).bFont(.headline).foregroundStyle(BColor.textPrimary)
                                Spacer()
                                Image(systemName: "chevron.down").font(.system(size: 12, weight: .bold)).foregroundStyle(BColor.textSecondary)
                            }
                            .padding(.horizontal, BSpacing.md)
                            .frame(height: BSize.field)
                            .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
                        }
                        .buttonStyle(.plain)
                    }
                    FailureBanner(failure: state.failure)
                }
                .padding(.bottom, BSpacing.md)
            }
            .scrollDismissesKeyboard(.interactively)
        } footer: {
            PrimaryButton("Continue", isLoading: state.isLoading) { model.send(.submitDetails(now: Date())) }
                .disabled(!draft.isComplete(now: now))
        }
        .onAppear { focused = autofocus ? .first : nil }
        .sheet(isPresented: $showsCountries) {
            CountryPicker(selection: draft.country) { country in
                var next = draft
                next.country = country
                model.send(.detailsEdited(next))
                showsCountries = false
            }
        }
    }

    private func bind(_ keyPath: WritableKeyPath<OnboardingState.DetailsDraft, String>) -> Binding<String> {
        Binding(
            get: { model.state.draft[keyPath: keyPath] },
            set: { value in
                var next = model.state.draft
                next[keyPath: keyPath] = value
                model.send(.detailsEdited(next))
            }
        )
    }

    @ViewBuilder
    private func dateProblem(_ problem: OnboardingState.DateProblem?) -> some View {
        switch problem {
        case .notADate: Text("That date doesn't exist.").bFont(.callout).foregroundStyle(BColor.danger)
        case .notAnAdult: Text("You must be 18 or older to use Borderless.").bFont(.callout).foregroundStyle(BColor.danger)
        case nil: EmptyView()
        }
    }

    private func field(_ title: LocalizedStringKey, text: Binding<String>, tag: Field, content: UITextContentType) -> some View {
        TextField(title, text: text)
            .textContentType(content)
            .textInputAutocapitalization(.words)
            .autocorrectionDisabled()
            .submitLabel(.next)
            .focused($focused, equals: tag)
            .onSubmit { focused = tag == .first ? .last : .date }
            .bFont(.body)
            .padding(.horizontal, BSpacing.md)
            .frame(height: BSize.field)
            .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            .accessibilityLabel(Text(title))
    }
}
