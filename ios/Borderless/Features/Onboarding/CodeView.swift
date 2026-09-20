import BorderlessUI
import SwiftUI

struct CodeView: View {
    let model: OnboardingViewModel
    @FocusState private var focused: Bool
    @Environment(\.autofocusFields) private var autofocus

    var body: some View {
        let state = model.state
        ScreenScaffold(title: "Enter the code", subtitle: "We sent a code to \(state.displayPhone).") {
            VStack(alignment: .leading, spacing: BSpacing.md) {
                ZStack {
                    OTPBoxes(code: state.code, length: OnboardingState.codeLength, hasError: state.failure != nil)
                    // The real input: invisible, owns focus and one-time-code autofill.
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
                if state.isLoading {
                    ProgressView().frame(minHeight: 44)
                } else {
                    resend(state)
                }
            }
        }
        .onAppear { focused = autofocus }
    }

    private func resend(_ state: OnboardingState) -> some View {
        TimelineView(.periodic(from: .now, by: 1)) { context in
            let remaining = state.resendRemaining(now: context.date)
            if remaining == .zero {
                Button("Resend code") { model.send(.resendCode(now: Date())) }
                    .bFont(.headline)
                    .foregroundStyle(BColor.textPrimary)
                    .frame(minHeight: 44)
                    .disabled(state.isLoading)
            } else {
                Text("Resend code in \(Self.clock(remaining))")
                    .bFont(.callout)
                    .foregroundStyle(BColor.textSecondary)
                    .frame(minHeight: 44)
            }
        }
    }

    private static func clock(_ duration: Duration) -> String {
        let seconds = Int(duration.components.seconds.magnitude) + (duration.components.attoseconds > 0 ? 1 : 0)
        return String(format: "%d:%02d", seconds / 60, seconds % 60)
    }
}
