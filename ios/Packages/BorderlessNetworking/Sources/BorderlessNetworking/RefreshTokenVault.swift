import Foundation
import Security

/// Where the long-lived refresh token rests between launches. The access
/// token is never stored: it is cheap to mint again from this.
public protocol RefreshTokenVault: Sendable {
    func load() -> String?
    func save(_ token: String) throws
    func clear()
}

public struct KeychainRefreshTokenVault: RefreshTokenVault {
    private let service: String
    private let account = "refresh-token-v1"

    public init(service: String = "app.borderless.auth") { self.service = service }

    private var query: [String: Any] {
        [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: service, kSecAttrAccount as String: account]
    }

    public func load() -> String? {
        var read = query
        read[kSecReturnData as String] = true
        read[kSecMatchLimit as String] = kSecMatchLimitOne
        var item: CFTypeRef?
        guard SecItemCopyMatching(read as CFDictionary, &item) == errSecSuccess, let data = item as? Data else { return nil }
        return String(data: data, encoding: .utf8)
    }

    public func save(_ token: String) throws {
        clear()
        var add = query
        add[kSecValueData as String] = Data(token.utf8)
        add[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        let status = SecItemAdd(add as CFDictionary, nil)
        guard status == errSecSuccess else { throw DeviceIdentityError(status: status) }
    }

    public func clear() { SecItemDelete(query as CFDictionary) }
}

public final class InMemoryRefreshTokenVault: RefreshTokenVault, @unchecked Sendable {
    private let lock = NSLock()
    private var token: String?
    public init(token: String? = nil) { self.token = token }
    public func load() -> String? { lock.lock(); defer { lock.unlock() }; return token }
    public func save(_ token: String) throws { lock.lock(); defer { lock.unlock() }; self.token = token }
    public func clear() { lock.lock(); defer { lock.unlock() }; token = nil }
}
