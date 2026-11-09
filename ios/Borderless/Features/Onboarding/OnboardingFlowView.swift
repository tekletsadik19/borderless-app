import BorderlessNetworking
import BorderlessUI
import SwiftUI

extension AppLanguage {
    /// Shown in the language's own script whatever the UI language is.
    var option: LanguageOption {
        switch self {
        case .english: LanguageOption(id: "en", nativeName: "English", englishName: "English")
        case .amharic: LanguageOption(id: "am", nativeName: "አማርኛ", englishName: "Amharic")
        case .afaanOromo: LanguageOption(id: "om", nativeName: "Afaan Oromoo", englishName: "Oromo")
        case .tigrinya: LanguageOption(id: "ti", nativeName: "ትግርኛ", englishName: "Tigrinya")
        }
    }
}

struct OnboardingFlowView: View {
    let model: OnboardingViewModel

    var body: some View {
        let state = model.state
        Group {
            if state.step == .welcome {
                WelcomeView(model: model)
            } else {
                VStack(spacing: 0) {
                    topBar(state)
                    screen(for: state.step)
                }
                .background(BColor.background.ignoresSafeArea())
            }
        }
        .animation(.easeInOut(duration: 0.2), value: state.step)
    }

    @ViewBuilder
    private func screen(for step: OnboardingState.Step) -> some View {
        switch step {
        case .welcome: EmptyView()
        case .phone: PhoneView(model: model)
        case .code: CodeView(model: model)
        case .createPasscode, .confirmPasscode, .enterPasscode: PasscodeView(model: model)
        case .personalDetails: PersonalDetailsView(model: model)
        case .kycIntro: KycIntroView(model: model)
        case .kycDocumentType: KycDocumentTypeView(model: model)
        case .kycCaptureDocument: KycCaptureView(model: model, isSelfie: false)
        case .kycSelfie: KycCaptureView(model: model, isSelfie: true)
        case .kycChecking: KycCheckingView()
        case .kycResult: KycResultView(model: model)
        case .biometrics:
            OptInView(
                icon: .scanSmiley,
                title: "Turn on Face ID",
                subtitle: "Unlock Borderless in a blink and keep your money safe.",
                primary: "Turn on Face ID",
                isLoading: model.state.isLoading,
                onPrimary: { model.send(.enableBiometrics) },
                onSkip: { model.send(.skipBiometrics) }
            )
        case .notifications:
            OptInView(
                icon: .bellRinging,
                title: "Stay in the loop",
                subtitle: "Get notified the moment your money arrives.",
                primary: "Allow notifications",
                isLoading: model.state.isLoading,
                onPrimary: { model.send(.enableNotifications) },
                onSkip: { model.send(.skipNotifications) }
            )
        }
    }

    private func topBar(_ state: OnboardingState) -> some View {
        HStack {
            if state.showsBack {
                Button { model.send(.back) } label: {
                    Ph(.caretLeft, .bold, size: 20)
                        .foregroundStyle(BColor.textPrimary)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .accessibilityLabel(Text("Back"))
                .padding(.leading, ScreenScaffold<EmptyView, EmptyView>.horizontalMargin - 16)
            }
            Spacer()
        }
        .frame(height: BSize.topBar)
    }
}

/// Inline validation / server error, shown right under the field it concerns.
struct FailureBanner: View {
    let failure: OnboardingState.Failure?

    var body: some View {
        if let failure {
            Text(failure.message)
                .bFont(.callout)
                .foregroundStyle(BColor.danger)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
                .accessibilityAddTraits(.updatesFrequently)
        }
    }
}

extension OnboardingState.Failure {
    var message: LocalizedStringKey {
        switch self {
        case .invalidCode: "That code isn't right. Try again."
        case .weakPasscode: "That passcode is too easy to guess. Choose another."
        case .passcodeMismatch: "The passcodes don't match. Start again."
        case .wrongPasscode: "That passcode isn't right. Try again."
        case .tooManyAttempts: "Too many attempts. Wait a bit and try again."
        case .deviceAlreadyRegistered: "This phone is already linked to another account. Sign in to that account, or use a different phone."
        case .network: "Something went wrong. Check your connection and try again."
        case .appleFailed: "Sign in with Apple didn't work. Try again or use your phone number."
        }
    }
}
