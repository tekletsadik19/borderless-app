import LocalAuthentication
import UserNotifications

/// The two system prompts onboarding triggers. Behind a protocol so tests
/// and UI tests never hit a real system alert.
protocol PermissionsClient: Sendable {
    func requestBiometrics() async -> Bool
    func requestNotifications() async -> Bool
}

struct SystemPermissionsClient: PermissionsClient {
    func requestBiometrics() async -> Bool {
        let context = LAContext()
        var error: NSError?
        guard context.canEvaluatePolicy(.deviceOwnerAuthenticationWithBiometrics, error: &error) else { return false }
        return (try? await context.evaluatePolicy(
            .deviceOwnerAuthenticationWithBiometrics,
            localizedReason: String(localized: "Turn on Face ID")
        )) ?? false
    }

    func requestNotifications() async -> Bool {
        (try? await UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .badge, .sound])) ?? false
    }
}

struct GrantingPermissionsClient: PermissionsClient {
    func requestBiometrics() async -> Bool { true }
    func requestNotifications() async -> Bool { true }
}
