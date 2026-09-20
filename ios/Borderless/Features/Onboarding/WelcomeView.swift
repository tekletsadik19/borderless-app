import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// The first screen: a dark hero with three value statements, a language
/// chip, and the two entry points. Always dark, in either appearance.
struct WelcomeView: View {
    let model: OnboardingViewModel
    @State private var page = 0
    @State private var showsLanguages = false

    private struct Page {
        let symbol: String
        let title: LocalizedStringKey
        let subtitle: LocalizedStringKey
    }

    private let pages = [
        Page(symbol: "paperplane.fill", title: "Send money home", subtitle: "Fast transfers from Europe to Ethiopia, in a few taps."),
        Page(symbol: "eye.fill", title: "See every fee upfront", subtitle: "No hidden markups. You see exactly what arrives before you pay."),
        Page(symbol: "location.fill", title: "Follow it live", subtitle: "Track every transfer in plain words, right up to the moment it arrives."),
    ]

    var body: some View {
        let state = model.state
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                HStack(spacing: BSpacing.xs) {
                    RoundedRectangle(cornerRadius: 9)
                        .fill(BColor.onHero)
                        .frame(width: 34, height: 34)
                        .overlay(Text("B").font(.system(size: 19, weight: .bold)).foregroundStyle(BColor.hero))
                    Text("Borderless").font(.system(size: 19, weight: .semibold)).foregroundStyle(BColor.onHero)
                }
                .accessibilityElement(children: .combine)
                Spacer()
                languageChip(state.language)
            }
            .frame(height: BSize.topBar)

            TabView(selection: $page) {
                ForEach(Array(pages.enumerated()), id: \.offset) { index, item in
                    VStack(alignment: .leading, spacing: BSpacing.lg) {
                        Circle()
                            .fill(BColor.heroSurface)
                            .frame(width: 172, height: 172)
                            .overlay(Image(systemName: item.symbol).font(.system(size: 64, weight: .semibold)).foregroundStyle(BColor.onHero))
                            .frame(maxWidth: .infinity, maxHeight: .infinity)
                            .accessibilityHidden(true)
                        VStack(alignment: .leading, spacing: BSpacing.xs) {
                            Text(item.title).bFont(.display).foregroundStyle(BColor.onHero)
                            Text(item.subtitle).bFont(.body).foregroundStyle(BColor.onHeroSecondary)
                        }
                        .fixedSize(horizontal: false, vertical: true)
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .tag(index)
                }
            }
            .tabViewStyle(.page(indexDisplayMode: .never))
            // Hero copy is display-sized already; capping keeps both buttons on screen.
            .dynamicTypeSize(...DynamicTypeSize.xxxLarge)

            PageDots(count: pages.count, current: page, onDark: true)
                .frame(maxWidth: .infinity)
                .padding(.vertical, BSpacing.md)

            if state.failure != nil {
                Text(state.failure?.message ?? "")
                    .bFont(.callout)
                    .foregroundStyle(BColor.danger)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.bottom, BSpacing.xs)
            }
            VStack(spacing: BSpacing.xs) {
                PrimaryButton("Continue with Apple", style: .onDark, systemImage: "apple.logo", isLoading: state.isLoading) { model.signInWithApple() }
                PrimaryButton("Create account", style: .heroSecondary) { model.send(.getStarted(.signUp)) }
                    .disabled(state.isLoading)
                PrimaryButton("Log in", style: .outlineOnDark) { model.send(.getStarted(.logIn)) }
                    .disabled(state.isLoading)
            }
            .padding(.bottom, BSpacing.md)
        }
        .padding(.horizontal, ScreenScaffold<EmptyView, EmptyView>.horizontalMargin)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(BColor.hero.ignoresSafeArea())
        .preferredColorScheme(.dark)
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
                Image(systemName: "globe").font(.system(size: 15, weight: .semibold))
                Text(language.option.nativeName).font(.system(size: 15, weight: .semibold))
                Image(systemName: "chevron.down").font(.system(size: 11, weight: .bold))
            }
            .foregroundStyle(BColor.onHero)
            .padding(.horizontal, BSpacing.sm)
            .frame(minHeight: 40)
            .background(BColor.heroSurface, in: Capsule())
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
