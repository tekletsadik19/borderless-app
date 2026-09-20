import BorderlessNetworking
import SwiftUI

@main
struct BorderlessApp: App {
    private let environment = AppEnvironment.live

    var body: some Scene {
        WindowGroup {
            OnboardingFlowView(model: OnboardingViewModel(identity: environment.identity))
        }
    }
}
