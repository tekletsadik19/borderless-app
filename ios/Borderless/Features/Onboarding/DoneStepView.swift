import BorderlessUI
import SwiftUI

struct DoneStepView: View {
    var body: some View {
        VStack(spacing: BSpacing.lg) {
            Spacer()
            Image(systemName: "checkmark.seal.fill")
                .font(.system(size: 72))
                .foregroundStyle(BColor.success)
                .accessibilityHidden(true)
            StepHeading(title: "You're all set", subtitle: "Your account is ready.")
                .multilineTextAlignment(.center)
            Spacer()
        }
    }
}
