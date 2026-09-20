import BorderlessUI
import SwiftUI

struct OTPStepView: View {
    let model: OnboardingViewModel
    @FocusState private var focused: Bool

    var body: some View {
        let state = model.state
        VStack(alignment: .leading, spacing: BSpacing.lg) {
            StepHeading(title: "Enter the code", subtitle: "Sent to \(state.identifier)")
            TextField(
                "000000",
                text: Binding(get: { state.code }, set: { model.send(.codeChanged($0)) })
            )
            .textContentType(.oneTimeCode)
            .keyboardType(.numberPad)
            .focused($focused)
            .multilineTextAlignment(.center)
            .font(.system(size: 32, weight: .semibold, design: .monospaced))
            .padding(BSpacing.md)
            .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            .overlay(RoundedRectangle(cornerRadius: BRadius.md).strokeBorder(BColor.separator))
            .onChange(of: state.code) { _, code in
                if code.count == OnboardingState.codeLength { model.send(.submitCode) }
            }
            FailureBanner(failure: state.failure)
            Button("Resend code") { model.send(.submitIdentifier) }
                .bFont(.callout)
                .foregroundStyle(BColor.brand)
                .disabled(state.isLoading)
            Spacer()
            PrimaryButton("Continue", isLoading: state.isLoading) { model.send(.submitCode) }
                .disabled(!state.canSubmitCode)
        }
        .onAppear { focused = true }
    }
}
