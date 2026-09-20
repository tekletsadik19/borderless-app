import BorderlessUI
import SwiftUI

struct PhoneView: View {
    let model: OnboardingViewModel
    @FocusState private var focused: Bool
    @Environment(\.autofocusFields) private var autofocus
    @State private var showsCountries = false

    var body: some View {
        let state = model.state
        ScreenScaffold(
            title: state.intent == .signUp ? "Create your account" : "Welcome back",
            subtitle: "Enter your phone number. We'll text you a code."
        ) {
            VStack(alignment: .leading, spacing: BSpacing.sm) {
                HStack(spacing: BSpacing.xs) {
                    Button { showsCountries = true } label: {
                        HStack(spacing: BSpacing.xxs) {
                            FlagIcon(regionCode: state.country.regionCode, size: 28)
                            Text("+\(state.country.dialCode)").bFont(.headline).foregroundStyle(BColor.textPrimary)
                            Image(systemName: "chevron.down").font(.system(size: 11, weight: .bold)).foregroundStyle(BColor.textSecondary)
                        }
                        .padding(.horizontal, BSpacing.sm)
                        .frame(height: BSize.field)
                        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
                    }
                    .accessibilityLabel(Text(state.country.localizedName))
                    .accessibilityValue(Text("+\(state.country.dialCode)"))

                    TextField("Phone number", text: Binding(get: { state.phone }, set: { model.send(.phoneChanged($0)) }))
                        .textContentType(.telephoneNumber)
                        .keyboardType(.numberPad)
                        .focused($focused)
                        .bFont(.body)
                        .monospacedDigit()
                        .padding(.horizontal, BSpacing.md)
                        .frame(height: BSize.field)
                        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
                        .overlay(
                            RoundedRectangle(cornerRadius: BRadius.md)
                                .strokeBorder(state.failure != nil ? BColor.danger : Color.clear, lineWidth: 2)
                        )
                }
                FailureBanner(failure: state.failure)
            }
        } footer: {
            VStack(spacing: BSpacing.sm) {
                Text("By continuing, you agree to our Terms and Privacy Policy.")
                    .bFont(.caption)
                    .foregroundStyle(BColor.textSecondary)
                    .multilineTextAlignment(.center)
                    .fixedSize(horizontal: false, vertical: true)
                PrimaryButton("Continue", isLoading: state.isLoading) { model.send(.submitPhone) }
                    .disabled(!state.canSubmitPhone)
            }
        }
        .onAppear { focused = autofocus }
        .sheet(isPresented: $showsCountries) {
            CountryPicker(selection: state.country) { country in
                model.send(.selectCountry(country))
                showsCountries = false
                focused = true
            }
        }
    }
}

struct CountryPicker: View {
    let selection: Country
    let onSelect: (Country) -> Void
    @State private var query = ""

    private var results: [Country] {
        let q = query.trimmingCharacters(in: .whitespaces).lowercased()
        guard !q.isEmpty else { return Country.all }
        return Country.all.filter { $0.localizedName.lowercased().contains(q) || $0.dialCode.hasPrefix(q.filter(\.isNumber)) && q.contains { $0.isNumber } }
    }

    var body: some View {
        NavigationStack {
            List(results) { country in
                Button { onSelect(country) } label: {
                    HStack(spacing: BSpacing.sm) {
                        FlagIcon(regionCode: country.regionCode, size: 32)
                        Text(country.localizedName).bFont(.body).foregroundStyle(BColor.textPrimary)
                        Spacer()
                        Text("+\(country.dialCode)").bFont(.body).foregroundStyle(BColor.textSecondary).monospacedDigit()
                        if country == selection { Image(systemName: "checkmark").foregroundStyle(BColor.ink) }
                    }
                    .frame(minHeight: 44)
                }
                .listRowBackground(BColor.background)
            }
            .listStyle(.plain)
            .searchable(text: $query, prompt: Text("Search"))
            .navigationTitle(Text("Choose your country"))
            .navigationBarTitleDisplayMode(.inline)
        }
        .presentationDetents([.large])
    }
}
