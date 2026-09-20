import BorderlessUI
import SwiftUI

struct IdentifierStepView: View {
    let model: OnboardingViewModel
    @FocusState private var focused: Bool

    var body: some View {
        let state = model.state
        VStack(alignment: .leading, spacing: BSpacing.lg) {
            StepHeading(title: "Your phone number or email", subtitle: "We'll send you a 6-digit code.")
            TextField(
                "Phone or email",
                text: Binding(get: { state.identifier }, set: { model.send(.identifierChanged($0)) })
            )
            .textContentType(.username)
            .keyboardType(.emailAddress)
            .textInputAutocapitalization(.never)
            .autocorrectionDisabled()
            .focused($focused)
            .bFont(.title)
            .padding(.horizontal, BSpacing.md)
            .frame(minHeight: 64)
            .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            .overlay(
                RoundedRectangle(cornerRadius: BRadius.md)
                    .strokeBorder(state.failure == nil ? (focused ? BColor.ink : Color.clear) : BColor.danger, lineWidth: 2)
            )
            .submitLabel(.continue)
            .onSubmit { model.send(.submitIdentifier) }
            FailureBanner(failure: state.failure)
            Spacer()
            PrimaryButton("Continue", isLoading: state.isLoading) { model.send(.submitIdentifier) }
                .disabled(!state.canSubmitIdentifier)
        }
        .onAppear { focused = true }
    }
}
