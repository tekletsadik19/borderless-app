import BorderlessNetworking
import BorderlessUI
import SwiftUI

struct OnboardingFlowView: View {
    @State var model: OnboardingViewModel

    var body: some View {
        let state = model.state
        VStack(spacing: 0) {
            header(state)
            Group {
                switch state.step {
                case .welcome: WelcomeStepView(model: model)
                case .language: LanguageStepView(model: model)
                case .identifier: IdentifierStepView(model: model)
                case .otp: OTPStepView(model: model)
                case .createPIN, .confirmPIN: PinStepView(model: model)
                case .done: DoneStepView()
                }
            }
            .transition(.opacity)
        }
        .padding(.horizontal, BSpacing.lg)
        .padding(.bottom, BSpacing.md)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(BColor.background.ignoresSafeArea())
        .animation(.easeInOut(duration: 0.2), value: state.step)
        .environment(\.locale, Locale(identifier: state.language?.localeIdentifier ?? Locale.current.identifier))
    }

    private func header(_ state: OnboardingState) -> some View {
        HStack(spacing: BSpacing.md) {
            if state.progress != nil {
                Button { model.send(.back) } label: {
                    Image(systemName: "chevron.backward")
                        .font(.system(size: 20, weight: .semibold))
                        .foregroundStyle(BColor.textPrimary)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .accessibilityLabel(Text("Back"))
                .opacity(state.step == .otp || state.step == .identifier || state.step == .confirmPIN || state.step == .language ? 1 : 0)
                if let progress = state.progress {
                    StepProgress(current: progress, total: OnboardingState.progressSteps)
                }
                Color.clear.frame(width: 44, height: 44)
            }
        }
        .frame(height: 52)
    }
}

/// Shared title/subtitle block so every step reads the same.
struct StepHeading: View {
    let title: LocalizedStringKey
    let subtitle: LocalizedStringKey?

    var body: some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Text(title).bFont(.largeTitle).foregroundStyle(BColor.textPrimary)
            if let subtitle {
                Text(subtitle).bFont(.body).foregroundStyle(BColor.textSecondary)
            }
        }
        .fixedSize(horizontal: false, vertical: true)
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityAddTraits(.isHeader)
    }
}

extension OnboardingState.Failure {
    var message: LocalizedStringKey {
        switch self {
        case .invalidCode: "That code isn't right. Try again."
        case .weakPIN: "That PIN is too easy to guess. Choose another."
        case .pinMismatch: "The PINs don't match. Start again."
        case .tooManyAttempts: "Too many attempts. Wait a bit and try again."
        case .network: "Something went wrong. Check your connection and try again."
        }
    }
}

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
