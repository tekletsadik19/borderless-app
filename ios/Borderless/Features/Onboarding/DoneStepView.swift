import BorderlessUI
import SwiftUI

struct DoneStepView: View {
    var body: some View {
        VStack(spacing: BSpacing.lg) {
            Spacer()
            Circle()
                .fill(BColor.accent)
                .frame(width: 96, height: 96)
                .overlay(Image(systemName: "checkmark").font(.system(size: 40, weight: .bold)).foregroundStyle(BColor.onInk))
                .accessibilityHidden(true)
            StepHeading(title: "You're all set", subtitle: "Your account is ready.")
                .multilineTextAlignment(.center)
            Spacer()
        }
    }
}
