import Foundation

/// A phone or tablet bound to the account (#22). On the real backend the
/// binding is proven with App Attest.
public struct SecurityDevice: Equatable, Identifiable, Sendable {
    public let id: String
    public let name: String
    public let system: String
    public let lastUsed: Date
    /// The phone asking. It can be frozen out but not removed from itself.
    public let isCurrent: Bool

    public init(id: String, name: String, system: String, lastUsed: Date, isCurrent: Bool) {
        self.id = id
        self.name = name
        self.system = system
        self.lastUsed = lastUsed
        self.isCurrent = isCurrent
    }
}

public struct AccountSecurityState: Equatable, Sendable {
    public var frozen: Bool
    public var devices: [SecurityDevice]
    public init(frozen: Bool, devices: [SecurityDevice]) {
        self.frozen = frozen
        self.devices = devices
    }
}

/// One line of the audit trail the backend keeps for every security change.
public struct SecurityAuditEvent: Equatable, Sendable {
    public enum Kind: Equatable, Sendable { case frozen, unfrozen, deviceRemoved(String) }
    public let kind: Kind
    public let date: Date
}

public enum SecurityError: Error, Equatable, Sendable { case network, cannotRemoveCurrentDevice, notFound }

public protocol AccountSecurityClient: Sendable {
    func state() async throws -> AccountSecurityState
    func setFrozen(_ frozen: Bool) async throws
    func removeDevice(id: String) async throws
}

/// The server's freeze flag, checked by every money-moving call. Shared by
/// the simulated clients so the rule holds no matter which one is asked.
public actor AccountGate {
    public private(set) var isFrozen = false
    public init(frozen: Bool = false) { isFrozen = frozen }
    public func set(_ frozen: Bool) { isFrozen = frozen }
}

public actor StubAccountSecurityClient: AccountSecurityClient {
    private let gate: AccountGate
    private var devices: [SecurityDevice]
    public private(set) var audit: [SecurityAuditEvent] = []

    public init(gate: AccountGate = AccountGate(), devices: [SecurityDevice]? = nil, now: Date = .now) {
        self.gate = gate
        self.devices = devices ?? [
            SecurityDevice(id: "this", name: "This iPhone", system: "iOS", lastUsed: now, isCurrent: true),
            SecurityDevice(id: "ipad", name: "iPad", system: "iPadOS", lastUsed: now.addingTimeInterval(-12 * 86_400), isCurrent: false),
        ]
    }

    public func state() async throws -> AccountSecurityState {
        AccountSecurityState(frozen: await gate.isFrozen, devices: devices)
    }

    public func setFrozen(_ frozen: Bool) async throws {
        guard await gate.isFrozen != frozen else { return }
        await gate.set(frozen)
        audit.append(SecurityAuditEvent(kind: frozen ? .frozen : .unfrozen, date: .now))
    }

    public func removeDevice(id: String) async throws {
        guard let device = devices.first(where: { $0.id == id }) else { throw SecurityError.notFound }
        guard !device.isCurrent else { throw SecurityError.cannotRemoveCurrentDevice }
        devices.removeAll { $0.id == id }
        audit.append(SecurityAuditEvent(kind: .deviceRemoved(id), date: .now))
    }
}
