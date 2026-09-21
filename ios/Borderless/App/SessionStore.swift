import BorderlessNetworking
import Foundation
import Security

/// What survives an app restart. Deliberately tiny: no PIN, no tokens the
/// UI needs. Unlocking is biometric; the server never accepts a PIN
/// without a fresh one-time code.
struct StoredSession: Codable, Equatable {
    let userID: String
    var languageRaw: Int32
    /// When false the user declined Face ID; the session opens straight
    /// into the app and sensitive actions must ask again (step-up).
    var biometricsEnabled: Bool
    var verification: VerificationStatus
    /// Shown on the Settings header. Optional so older saved sessions still load.
    var firstName: String?
    var lastName: String?
    var phone: String?

    var language: AppLanguage { AppLanguage(rawValue: languageRaw) ?? .english }
}

protocol SessionStore: Sendable {
    func load() -> StoredSession?
    func save(_ session: StoredSession) throws
    func clear()
}

/// Keychain-backed store. `AfterFirstUnlockThisDeviceOnly` keeps it out of
/// backups and off other devices.
struct KeychainSessionStore: SessionStore {
    private let service = "app.borderless.session"
    private let account = "current"

    private var baseQuery: [String: Any] {
        [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: service, kSecAttrAccount as String: account]
    }

    func load() -> StoredSession? {
        var query = baseQuery
        query[kSecReturnData as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitOne
        var item: CFTypeRef?
        guard SecItemCopyMatching(query as CFDictionary, &item) == errSecSuccess, let data = item as? Data else { return nil }
        return try? JSONDecoder().decode(StoredSession.self, from: data)
    }

    func save(_ session: StoredSession) throws {
        clear()
        var query = baseQuery
        query[kSecValueData as String] = try JSONEncoder().encode(session)
        query[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        let status = SecItemAdd(query as CFDictionary, nil)
        guard status == errSecSuccess else { throw NSError(domain: NSOSStatusErrorDomain, code: Int(status)) }
    }

    func clear() {
        SecItemDelete(baseQuery as CFDictionary)
    }
}
