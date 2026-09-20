import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Create, confirm and enter share one layout: title, dots, keypad.
struct PasscodeView: View {
    let model: OnboardingViewModel

    var body: some View {
        let state = model.state
        let typed = state.step == .confirmPasscode ? state.confirmPasscode.count : state.passcode.count
        ScreenScaffold(title: title(state.step), subtitle: subtitle(state.step)) {
            VStack(spacing: BSpacing.md) {
                PinDots(length: PinPolicy.length, filled: typed, hasError: state.failure != nil)
                    .frame(maxWidth: .infinity)
                    .padding(.top, BSpacing.md)
                FailureBanner(failure: state.failure)
            }
        } footer: {
            NumberPad(onDigit: { model.send(.passcodeDigit($0)) }, onDelete: { model.send(.passcodeDelete) })
                .disabled(state.isLoading)
        }
    }

    private func title(_ step: OnboardingState.Step) -> LocalizedStringKey {
        switch step {
        case .confirmPasscode: "Confirm your passcode"
        case .enterPasscode: "Enter your passcode"
        default: "Create a passcode"
        }
    }

    private func subtitle(_ step: OnboardingState.Step) -> LocalizedStringKey? {
        switch step {
        case .confirmPasscode: nil
        case .enterPasscode: "Welcome back. Enter your passcode to log in."
        default: "You'll use it to log in on a new device. Avoid 123456 or 111111."
        }
    }
}
