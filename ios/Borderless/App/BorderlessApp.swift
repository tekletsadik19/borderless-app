import BorderlessNetworking
import SwiftUI

@main
struct BorderlessApp: App {
    @State private var model = AppModel(
        store: KeychainSessionStore(),
        biometrics: LocalBiometricAuthenticator(),
        identity: StubIdentityClient()
    )

    var body: some Scene {
        WindowGroup {
            AppRootView(model: model)
        }
    }
}
