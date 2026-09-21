import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Settings > Security > Change passcode. Reuses PinDots and NumberPad from onboarding.
struct ChangePasscodeView: View {
    let model: ChangePasscodeViewModel
    let onDone: () -> Void

    var body: some View {
        let state = model.state
        VStack(spacing: 0) {
            HStack {
                Spacer()
                if state.step != .success {
                    Button("Cancel", action: onDone)
                        .bFont(.headline)
                        .foregroundStyle(BColor.textPrimary)
                        .frame(minHeight: 44)
                }
            }
            .padding(.horizontal, BSpacing.lg)
            if state.step == .success { success } else { entry(state) }
        }
        .background(BColor.background)
    }

    private func entry(_ state: ChangePasscodeState) -> some View {
        ScreenScaffold(title: title(state.step), subtitle: subtitle(state.step)) {
            VStack(spacing: BSpacing.md) {
                Spacer(minLength: 0)
                PinDots(length: PinPolicy.length, filled: state.typedCount, hasError: state.failure != nil)
                if let failure = state.failure {
                    Text(message(failure))
                        .bFont(.callout)
                        .foregroundStyle(BColor.danger)
                        .multilineTextAlignment(.center)
                        .fixedSize(horizontal: false, vertical: true)
                        .frame(maxWidth: .infinity)
                        .accessibilityAddTraits(.updatesFrequently)
                }
                Spacer(minLength: 0)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        } footer: {
            NumberPad(style: .round, onDigit: { model.send(.digit(Character(String($0)))) }, onDelete: { model.send(.delete) })
                .disabled(state.isLoading || state.isLockedOut)
        }
    }

    private var success: some View {
        ScreenScaffold(title: "Passcode changed", subtitle: "Use your new passcode next time you log in. You're still signed in on this phone.") {
            VStack {
                Spacer(minLength: 0)
                Ph(.checkCircle, .fill, size: 72).foregroundStyle(BColor.success).accessibilityHidden(true)
                Spacer(minLength: 0)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        } footer: {
            PrimaryButton("Done", action: onDone)
        }
    }

    private func title(_ step: ChangePasscodeState.Step) -> LocalizedStringKey {
        switch step {
        case .enterCurrent: "Enter your current passcode"
        case .createNew: "Create a new passcode"
        case .confirmNew: "Confirm your new passcode"
        case .success: "Passcode changed"
        }
    }

    private func subtitle(_ step: ChangePasscodeState.Step) -> LocalizedStringKey? {
        switch step {
        case .enterCurrent: "We check it with Borderless, it is never saved on this phone."
        case .createNew: "Six digits. Avoid 123456 or 111111."
        case .confirmNew: "Enter it once more to confirm."
        case .success: nil
        }
    }

    private func message(_ failure: ChangePasscodeState.Failure) -> LocalizedStringKey {
        switch failure {
        case .wrongCurrent(let left): "That isn't your current passcode. \(left) tries left before we pause changes."
        case .lockedOut(let after): "Too many wrong tries. For your security, try again in \(Int(after.components.seconds / 60)) minutes."
        case .weakNew: "That passcode is too easy to guess. Don't use the same digit repeated or a straight run like 123456."
        case .sameAsCurrent: "Your new passcode must be different from your current one."
        case .mismatch: "The passcodes didn't match. Create your new passcode again."
        case .network: "Something went wrong. Check your connection and try again."
        }
    }
}

/// Owns the view model so the flow restarts fresh each time the sheet opens.
struct ChangePasscodeSheet: View {
    @State private var model: ChangePasscodeViewModel
    let onDone: () -> Void

    init(identity: any IdentityClient, onDone: @escaping () -> Void) {
        _model = State(initialValue: ChangePasscodeViewModel(identity: identity))
        self.onDone = onDone
    }

    var body: some View { ChangePasscodeView(model: model, onDone: onDone).interactiveDismissDisabled(model.state.isLoading) }
}
