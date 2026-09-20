import BorderlessUI
import SwiftUI

struct OTPStepView: View {
    let model: OnboardingViewModel
    @FocusState private var focused: Bool

    var body: some View {
        let state = model.state
        VStack(alignment: .leading, spacing: BSpacing.lg) {
            StepHeading(title: "Enter the code", subtitle: "Sent to \(state.identifier)")
            ZStack {
                OTPBoxes(code: state.code, length: OnboardingState.codeLength, hasError: state.failure != nil)
                // The real input: invisible, owns focus and the one-time-code autofill.
                TextField("", text: Binding(get: { state.code }, set: { model.send(.codeChanged($0)) }))
                    .textContentType(.oneTimeCode)
                    .keyboardType(.numberPad)
                    .focused($focused)
                    .foregroundStyle(.clear)
                    .tint(.clear)
                    .opacity(0.02)
                    .accessibilityLabel(Text("Enter the code"))
            }
            .contentShape(Rectangle())
            .onTapGesture { focused = true }
            .onChange(of: state.code) { _, code in
                if code.count == OnboardingState.codeLength { model.send(.submitCode) }
            }
            FailureBanner(failure: state.failure)
            Button("Resend code") { model.send(.submitIdentifier) }
                .bFont(.headline)
                .foregroundStyle(BColor.textPrimary)
                .disabled(state.isLoading)
            Spacer()
            PrimaryButton("Continue", isLoading: state.isLoading) { model.send(.submitCode) }
                .disabled(!state.canSubmitCode)
        }
        .onAppear { focused = true }
    }
}
