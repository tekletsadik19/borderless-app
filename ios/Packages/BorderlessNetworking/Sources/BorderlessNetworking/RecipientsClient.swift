import Foundation

/// How the money reaches the recipient. Mirrors `recipients.v1.PayoutRail`.
public enum PayoutRail: String, CaseIterable, Sendable, Identifiable {
    case telebirr, mpesa, kacha, yaya, bank, cbeBirr
    /// No account or wallet: the recipient shows ID at an agent location
    /// (#45). `Recipient.accountReference` holds the `CashPickupLocation`
    /// raw value instead of an account number for this rail.
    case cashPickup

    public var id: String { rawValue }

    /// Provider names are proper nouns, shown the same in every language.
    public var displayName: String {
        switch self {
        case .telebirr: "telebirr"
        case .mpesa: "M-Pesa"
        case .kacha: "Kacha"
        case .yaya: "Yaya"
        case .bank: "Bank"
        case .cbeBirr: "CBE Birr"
        case .cashPickup: "Cash pickup"
        }
    }

    /// Whether this rail has an account/wallet a name check can run
    /// against. Cash pickup has neither — the recipient is identified in
    /// person, not by a network lookup ahead of time.
    public var hasAccountLookup: Bool { self != .cashPickup }

    /// The registry id `partner-adapters` uses for this rail.
    public var partnerID: String { rawValue }
}

/// A cash-pickup agent location (#45). A short, simulated list — the real
/// set comes from whichever pickup network is signed.
public enum CashPickupLocation: String, CaseIterable, Sendable, Identifiable {
    case addisAbabaBole, addisAbabaMerkato, adama, bahirDar, hawassa, mekelle

    public var id: String { rawValue }

    public var displayName: String {
        switch self {
        case .addisAbabaBole: "Addis Ababa – Bole"
        case .addisAbabaMerkato: "Addis Ababa – Merkato"
        case .adama: "Adama"
        case .bahirDar: "Bahir Dar"
        case .hawassa: "Hawassa"
        case .mekelle: "Mekelle"
        }
    }
}

public struct Recipient: Identifiable, Equatable, Sendable {
    public let id: String
    public let rail: PayoutRail
    public let accountReference: String
    /// What the sender calls them ("Mom").
    public let displayName: String
    /// The name the payout network has on file, confirmed by the sender.
    public let resolvedName: String

    public init(id: String, rail: PayoutRail, accountReference: String, displayName: String, resolvedName: String) {
        self.id = id
        self.rail = rail
        self.accountReference = accountReference
        self.displayName = displayName
        self.resolvedName = resolvedName
    }
}

public enum RecipientError: Error, Equatable, Sendable {
    case nameMismatch
    /// This account is already saved.
    case duplicate
    case notFound
    case network
}

public protocol RecipientsClient: Sendable {
    func list() async throws -> [Recipient]
    /// The registered holder of an account, or nil when the network has no such account.
    func checkName(rail: PayoutRail, accountReference: String) async throws -> String?
    func add(rail: PayoutRail, accountReference: String, displayName: String, confirmedResolvedName: String) async throws -> Recipient
    /// Changes what the sender calls them. The account and its confirmed name never change.
    func rename(id: String, displayName: String) async throws -> Recipient
    /// Removes a saved recipient. Past transfers and receipts are unaffected.
    func remove(id: String) async throws
}

/// In-memory stand-in. Names are derived from the account number so the
/// same number always resolves to the same person; numbers ending in
/// `00` are "unknown accounts", to exercise the not-found path.
public actor StubRecipientsClient: RecipientsClient {
    private static let names = ["Abebe Kebede", "Selam Tesfaye", "Tigist Alemu", "Dawit Bekele", "Hana Girma", "Yonas Haile", "Meron Assefa"]

    private let latency: Duration
    private var recipients: [Recipient] = []

    public init(latency: Duration = .milliseconds(350), seed: [Recipient] = []) {
        self.latency = latency
        recipients = seed
    }

    /// The people a demo sender has already saved.
    public static let demoRecipients = [
        Recipient(id: "demo-mom", rail: .telebirr, accountReference: "911223344", displayName: "Mom", resolvedName: "Tigist Alemu"),
        Recipient(id: "demo-dawit", rail: .mpesa, accountReference: "700556677", displayName: "Brother Dawit", resolvedName: "Dawit Bekele"),
        Recipient(id: "demo-hana", rail: .kacha, accountReference: "922334455", displayName: "Hana", resolvedName: "Hana Girma"),
    ]

    public static func resolvedName(for reference: String) -> String? {
        let digits = reference.filter(\.isNumber)
        guard digits.count >= 9, !digits.hasSuffix("00") else { return nil }
        return names[digits.reduce(0) { $0 + Int(String($1))! } % names.count]
    }

    public func list() async throws -> [Recipient] {
        try await Task.sleep(for: latency)
        return recipients
    }

    public func checkName(rail: PayoutRail, accountReference: String) async throws -> String? {
        try await Task.sleep(for: latency)
        return Self.resolvedName(for: accountReference)
    }

    public func add(rail: PayoutRail, accountReference: String, displayName: String, confirmedResolvedName: String) async throws -> Recipient {
        try await Task.sleep(for: latency)
        // Cash pickup has no network record to check the name against —
        // the sender's own declaration is what's confirmed at the counter.
        if rail.hasAccountLookup {
            guard Self.resolvedName(for: accountReference) == confirmedResolvedName else { throw RecipientError.nameMismatch }
        }
        guard !recipients.contains(where: { $0.rail == rail && $0.accountReference == accountReference }) else { throw RecipientError.duplicate }
        let recipient = Recipient(
            id: UUID().uuidString, rail: rail, accountReference: accountReference,
            displayName: displayName, resolvedName: confirmedResolvedName
        )
        recipients.append(recipient)
        return recipient
    }

    public func rename(id: String, displayName: String) async throws -> Recipient {
        try await Task.sleep(for: latency)
        guard let index = recipients.firstIndex(where: { $0.id == id }) else { throw RecipientError.notFound }
        let old = recipients[index]
        let renamed = Recipient(id: old.id, rail: old.rail, accountReference: old.accountReference, displayName: displayName, resolvedName: old.resolvedName)
        recipients[index] = renamed
        return renamed
    }

    public func remove(id: String) async throws {
        try await Task.sleep(for: latency)
        guard recipients.contains(where: { $0.id == id }) else { throw RecipientError.notFound }
        recipients.removeAll { $0.id == id }
    }
}
