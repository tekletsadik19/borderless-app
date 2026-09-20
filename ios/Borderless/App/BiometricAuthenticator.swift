import LocalAuthentication

enum BiometricResult: Equatable { case success, cancelled, unavailable }

protocol BiometricAuthenticator: Sendable {
    func authenticate(reason: String) async -> BiometricResult
}

/// Face ID / Touch ID with the device passcode as the fallback, so a
/// user whose face fails is not locked out of their own app.
struct LocalBiometricAuthenticator: BiometricAuthenticator {
    func authenticate(reason: String) async -> BiometricResult {
        let context = LAContext()
        var error: NSError?
        guard context.canEvaluatePolicy(.deviceOwnerAuthentication, error: &error) else { return .unavailable }
        do {
            return try await context.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: reason) ? .success : .cancelled
        } catch {
            return .cancelled
        }
    }
}
