import BorderlessUI
import SwiftUI

/// Shown on every launch when a session exists. Prompts for Face ID
/// immediately, like a banking app, with a manual retry and an escape
/// hatch back to full sign-in.
struct LockedView: View {
    let model: AppModel
    @State private var didPrompt = false

    var body: some View {
        VStack(spacing: BSpacing.lg) {
            Spacer()
            RoundedRectangle(cornerRadius: BRadius.lg)
                .fill(BColor.ink)
                .frame(width: 72, height: 72)
                .overlay(Text("B").font(.system(size: 40, weight: .bold)).foregroundStyle(BColor.onInk))
                .accessibilityHidden(true)
            VStack(spacing: BSpacing.xs) {
                Text("Welcome back").bFont(.largeTitle).foregroundStyle(BColor.textPrimary)
                Text("Use Face ID or your device passcode.").bFont(.body).foregroundStyle(BColor.textSecondary)
            }
            .multilineTextAlignment(.center)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, BSpacing.lg)
            Spacer()
            VStack(spacing: BSpacing.sm) {
                PrimaryButton("Unlock") { Task { await unlock() } }
                PrimaryButton("Sign in again", style: .secondary) { model.signOut() }
            }
            .padding(.horizontal, BSpacing.lg)
        }
        .padding(.bottom, BSpacing.md)
        .task {
            guard !didPrompt else { return }
            didPrompt = true
            await unlock()
        }
    }

    private func unlock() async {
        await model.unlock(reason: String(localized: "Use Face ID or your device passcode."))
    }
}
