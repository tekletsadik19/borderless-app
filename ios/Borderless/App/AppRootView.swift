import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Switches between the startup phases and applies the chosen language to
/// everything beneath it.
struct AppRootView: View {
    let model: AppModel

    var body: some View {
        ZStack {
            BColor.background.ignoresSafeArea()
            switch model.phase {
            case .launching: SplashView()
            case .onboarding: OnboardingFlowView(model: model.onboarding)
            case .locked: LockedView(model: model)
            case .main: MainTabView(model: model)
            }
        }
        .animation(.easeInOut(duration: 0.3), value: model.phase)
        .environment(\.locale, Locale(identifier: model.language.localeIdentifier))
        .task { await model.start() }
        .onChange(of: model.phase) { _, phase in LaunchTimer.report("phase-\(phase)") }
    }
}
