import BorderlessUI
import SwiftUI

/// Serves both "create" and "confirm": same keypad, different title.
struct PinStepView: View {
    let model: OnboardingViewModel

    var body: some View {
        let state = model.state
        let isConfirming = state.step == .confirmPIN
        VStack(spacing: BSpacing.lg) {
            StepHeading(
                title: isConfirming ? "Confirm your PIN" : "Create your PIN",
                subtitle: isConfirming ? nil : "Choose 6 digits you'll remember. Avoid 123456 or 111111."
            )
            PinDots(length: 6, filled: isConfirming ? state.confirmPIN.count : state.pin.count, hasError: state.failure != nil)
                .padding(.top, BSpacing.lg)
            FailureBanner(failure: state.failure)
            Spacer(minLength: BSpacing.md)
            NumberPad(onDigit: { model.send(.pinDigit($0)) }, onDelete: { model.send(.pinDelete) })
                .disabled(state.isLoading)
        }
    }
}
