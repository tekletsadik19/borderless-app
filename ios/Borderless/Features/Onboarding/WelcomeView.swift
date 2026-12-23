import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// The first screen. One confident statement, the route it is about, and
/// the ways in. No carousel: the value is said once, in big type.
struct WelcomeView: View {
    let model: OnboardingViewModel
    @State private var showsLanguages = false

    var body: some View {
        let state = model.state
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                HStack(spacing: BSpacing.xs) {
                    BorderlessMark(size: 30)
                    Text("Borderless").bFont(.title).foregroundStyle(BColor.textPrimary)
                }
                .accessibilityElement(children: .combine)
                Spacer()
                languageChip(state.language)
            }
            .frame(height: BSize.topBar)

            Spacer(minLength: BSpacing.md)

            VStack(alignment: .leading, spacing: BSpacing.sm) {
                Text("Selam").bFont(.headline).foregroundStyle(BColor.accent)
                Text("Send money home.").bFont(.hero).foregroundStyle(BColor.textPrimary)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityAddTraits(.isHeader)
                Text("Every fee shown before you pay. Follow every transfer live.")
                    .bFont(.body).foregroundStyle(BColor.textSecondary)
                    .fixedSize(horizontal: false, vertical: true)
            }

            SampleQuoteCard()
                .padding(.top, BSpacing.lg)

            Spacer(minLength: BSpacing.md)

            if state.failure != nil {
                Text(state.failure?.message ?? "")
                    .bFont(.callout)
                    .foregroundStyle(BColor.danger)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.bottom, BSpacing.xs)
            }
            VStack(spacing: BSpacing.xs) {
                PrimaryButton("Create account") { model.send(.getStarted(.signUp)) }
                    .disabled(state.isLoading)
                PrimaryButton("Continue with Apple", style: .ink, systemImage: "apple.logo", isLoading: state.isLoading) { model.signInWithApple() }
                PrimaryButton("Log in", style: .outline) { model.send(.getStarted(.logIn)) }
                    .disabled(state.isLoading)
            }
            .padding(.bottom, BSpacing.md)
        }
        .padding(.horizontal, ScreenScaffold<EmptyView, EmptyView>.horizontalMargin)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background {
            ZStack(alignment: .topTrailing) {
                BColor.background
                // A soft brand-blue glow behind the headline: the gradient as atmosphere.
                RadialGradient(colors: [BColor.accentStart.opacity(0.20), .clear], center: .topTrailing, startRadius: 0, endRadius: 420)
                    .frame(maxWidth: 520, maxHeight: 520)
            }
            .ignoresSafeArea()
        }
        .sheet(isPresented: $showsLanguages) {
            LanguageSheet(selection: state.language) { language in
                model.send(.selectLanguage(language))
                showsLanguages = false
            }
            .presentationDetents([.height(440)])
            .presentationDragIndicator(.visible)
        }
    }

    private func languageChip(_ language: AppLanguage) -> some View {
        Button { showsLanguages = true } label: {
            HStack(spacing: BSpacing.xxs) {
                Ph(.globe, .bold, size: 16)
                Text(language.option.nativeName).bFont(.headline)
                Ph(.caretDown, .bold, size: 12)
            }
            .foregroundStyle(BColor.textPrimary)
            .padding(.horizontal, BSpacing.sm)
            .frame(minHeight: 40)
            .background(BColor.surface, in: Capsule())
        }
        .accessibilityLabel(Text("Language"))
        .accessibilityValue(Text(language.option.nativeName))
    }
}

/// Language list in a sheet; shared by the welcome chip.
struct LanguageSheet: View {
    let selection: AppLanguage
    let onSelect: (AppLanguage) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: BSpacing.sm) {
            Text("Language").bFont(.title).foregroundStyle(BColor.textPrimary)
                .padding(.top, BSpacing.lg)
            LanguagePickerView(options: AppLanguage.allCases.map(\.option), selection: selection.option.id) { option in
                if let language = AppLanguage.allCases.first(where: { $0.option.id == option.id }) { onSelect(language) }
            }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, ScreenScaffold<EmptyView, EmptyView>.horizontalMargin)
        .background(BColor.background.ignoresSafeArea())
        .environment(\.locale, Locale(identifier: selection.localeIdentifier))
    }
}

/// A real sample of the product's promise, computed with the same arithmetic
/// the backend uses: fee first, then the rate, then what arrives.
private struct SampleQuoteCard: View {
    @Environment(\.locale) private var locale
    private let send = Money.eur(10_000)

    var body: some View {
        let quote = StubQuotesClient.compute(send: send)
        VStack(alignment: .leading, spacing: BSpacing.sm) {
            HStack(spacing: BSpacing.xs) {
                FlagIcon(regionCode: "EU", size: 26)
                Text("You send").bFont(.callout).foregroundStyle(BColor.textSecondary).lineLimit(2)
                Spacer(minLength: BSpacing.xs)
                Text(send.formatted(in: locale)).bFont(.headline).foregroundStyle(BColor.textPrimary).monospacedDigit()
                    .lineLimit(1).minimumScaleFactor(0.5).layoutPriority(1)
            }
            HStack(spacing: BSpacing.xs) {
                FlagIcon(regionCode: "ET", size: 26)
                Text("They receive").bFont(.callout).foregroundStyle(BColor.textSecondary).lineLimit(2)
                Spacer(minLength: BSpacing.xs)
                Text(quote.receive.formatted(in: locale)).bFont(.title).foregroundStyle(BGradient.accent).monospacedDigit()
                    .lineLimit(1).minimumScaleFactor(0.5).layoutPriority(1)
            }
            Text("Fee \(quote.fee.formatted(in: locale)) · Rate 1 EUR = \(StubQuotesClient.exchangeRate.formatted(.number.precision(.fractionLength(2)).locale(locale))) ETB")
                .bFont(.caption).foregroundStyle(BColor.textSecondary)
        }
        .padding(BSpacing.md)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.lg))
        .accessibilityElement(children: .combine)
    }
}
