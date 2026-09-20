import BorderlessUI
import SwiftUI

struct WelcomeStepView: View {
    let model: OnboardingViewModel

    var body: some View {
        VStack(alignment: .leading, spacing: BSpacing.lg) {
            Spacer()
            RoundedRectangle(cornerRadius: BRadius.lg)
                .fill(BColor.ink)
                .frame(width: 72, height: 72)
                .overlay(Text("B").font(.system(size: 40, weight: .bold)).foregroundStyle(BColor.onInk))
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: BSpacing.xs) {
                Text("Borderless").bFont(.display).foregroundStyle(BColor.textPrimary)
                Text("Send money home, simply.").bFont(.title).foregroundStyle(BColor.textSecondary)
            }
            .fixedSize(horizontal: false, vertical: true)
            Spacer()
            PrimaryButton("Get started") { model.send(.getStarted) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}
