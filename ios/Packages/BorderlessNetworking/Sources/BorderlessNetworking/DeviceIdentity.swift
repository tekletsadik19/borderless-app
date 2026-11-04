import CryptoKit
import Foundation
import Security

/// The device's signing key: what the server binds an account to, so a
/// stolen PIN or one-time code on another phone is not enough.
public protocol DeviceIdentity: Sendable {
    /// Raw 32-byte Ed25519 public key.
    func publicKey() throws -> Data
    func sign(_ message: Data) throws -> Data
}

/// What the server accepts as a device attestation while real App Attest
/// is not yet integrated. It proves possession of the private key and
/// nothing about the hardware or app integrity, so the backend only
/// accepts it with `AUTH_ENV=development`. Replace this one function with
/// an App Attest assertion before launch; nothing else changes.
public enum SimulatedAttestation {
    public static let platform = "IOS_APP_ATTEST"

    public static func make(_ identity: any DeviceIdentity) throws -> (publicKey: String, object: Data) {
        let publicKey = try identity.publicKey().base64EncodedString()
        let statement = Data(SHA256.hash(data: Data("borderless-dev-attestation-v1:\(platform):\(publicKey)".utf8)))
        return (publicKey, try identity.sign(statement))
    }
}

public struct DeviceIdentityError: Error, Equatable { public let status: OSStatus }

/// Ed25519 key kept in the Keychain, readable only after first unlock and
/// never migrated to another device or backup.
public struct KeychainDeviceIdentity: DeviceIdentity {
    private static let lock = NSLock()
    private let service: String
    private let account = "device-signing-key-v1"

    public init(service: String = "app.borderless.device") { self.service = service }

    public func publicKey() throws -> Data { try privateKey().publicKey.rawRepresentation }

    public func sign(_ message: Data) throws -> Data { try privateKey().signature(for: message) }

    private var query: [String: Any] {
        [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: service, kSecAttrAccount as String: account]
    }

    private func privateKey() throws -> Curve25519.Signing.PrivateKey {
        // One creator at a time, or two first-launch callers could mint different keys.
        Self.lock.lock()
        defer { Self.lock.unlock() }
        var read = query
        read[kSecReturnData as String] = true
        read[kSecMatchLimit as String] = kSecMatchLimitOne
        var item: CFTypeRef?
        let found = SecItemCopyMatching(read as CFDictionary, &item)
        if found == errSecSuccess, let data = item as? Data, let key = try? Curve25519.Signing.PrivateKey(rawRepresentation: data) {
            return key
        }
        let key = Curve25519.Signing.PrivateKey()
        var add = query
        add[kSecValueData as String] = key.rawRepresentation
        add[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        SecItemDelete(query as CFDictionary)
        let status = SecItemAdd(add as CFDictionary, nil)
        guard status == errSecSuccess else { throw DeviceIdentityError(status: status) }
        return key
    }
}

/// For tests and previews: a key that lives and dies with the process.
public final class InMemoryDeviceIdentity: DeviceIdentity, @unchecked Sendable {
    private let key = Curve25519.Signing.PrivateKey()
    public init() {}
    public func publicKey() throws -> Data { key.publicKey.rawRepresentation }
    public func sign(_ message: Data) throws -> Data { try key.signature(for: message) }
}
