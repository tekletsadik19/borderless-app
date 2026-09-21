import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Create, confirm and enter share one layout: title, dots, keypad.
struct PasscodeView: View {
    let model: OnboardingViewModel

    var body: some View {
        let state = model.state
        let typed = state.step == .confirmPasscode ? state.confirmPasscode.count : state.passcode.count
        ScreenScaffold(title: title(state.step, resetting: state.isResetting), subtitle: subtitle(state.step, resetting: state.isResetting)) {
            // Dots sit in the middle of the free space above the keypad; the
            // error line has reserved room so nothing jumps when it appears.
            VStack(spacing: BSpacing.md) {
                Spacer(minLength: 0)
                PinDots(length: PinPolicy.length, filled: typed, hasError: state.failure != nil)
                FailureBanner(failure: state.failure)
                    .frame(maxWidth: .infinity, minHeight: 44, alignment: .top)
                Spacer(minLength: 0)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        } footer: {
            VStack(spacing: BSpacing.xs) {
                if state.step == .enterPasscode {
                    Button("Forgot passcode?") { model.send(.forgotPasscode) }
                        .bFont(.headline)
                        .foregroundStyle(BColor.textPrimary)
                        .frame(minHeight: 44)
                        .disabled(state.isLoading)
                }
                NumberPad(style: .round, onDigit: { model.send(.passcodeDigit($0)) }, onDelete: { model.send(.passcodeDelete) })
                    .disabled(state.isLoading)
            }
        }
    }

    private func title(_ step: OnboardingState.Step, resetting: Bool) -> LocalizedStringKey {
        switch step {
        case .confirmPasscode: "Confirm your passcode"
        case .enterPasscode: "Enter your passcode"
        default: resetting ? "Set a new passcode" : "Create a passcode"
        }
    }

    private func subtitle(_ step: OnboardingState.Step, resetting: Bool) -> LocalizedStringKey? {
        switch step {
        case .confirmPasscode: "Enter it once more to confirm."
        case .enterPasscode: "Welcome back. Enter your passcode to log in."
        default: resetting
            ? "Your old passcode will stop working, and you'll be logged out on your other devices."
            : "You'll use it to log in on a new device. Avoid 123456 or 111111."
        }
    }
}
