import Foundation

/// What a member of a family pot may do (#28).
public enum PotRole: String, CaseIterable, Sendable {
    case owner, withdrawer, contributor
    public var canContribute: Bool { true }
    /// Only members who may send from the pot.
    public var canWithdraw: Bool { self != .contributor }
    public var canManageMembers: Bool { self == .owner }
}

public struct PotMember: Equatable, Identifiable, Sendable {
    public let id: String
    public let name: String
    public var role: PotRole
    public init(id: String, name: String, role: PotRole) {
        self.id = id
        self.name = name
        self.role = role
    }
}

/// A line every member can see: who put money in, or who sent it out.
public struct PotEntry: Equatable, Identifiable, Sendable {
    public enum Kind: Equatable, Sendable { case contribution, payout }
    public let id: String
    public let kind: Kind
    public let memberName: String
    public let money: Money
    public let date: Date
    public init(id: String, kind: Kind, memberName: String, money: Money, date: Date) {
        self.id = id
        self.kind = kind
        self.memberName = memberName
        self.money = money
        self.date = date
    }
}

/// Its own ledger account: the balance here is never a member's balance.
public struct FamilyPot: Equatable, Identifiable, Sendable {
    public let id: String
    public let name: String
    /// Who the pot pays out to, usually a parent.
    public let beneficiaryName: String
    public var balance: Money
    public var members: [PotMember]
    public var entries: [PotEntry]
    public let inviteLink: String
}

public enum PotError: Error, Equatable, Sendable { case notAllowed, insufficientFunds, notFound, network }

public protocol FamilyPotClient: Sendable {
    func pot() async throws -> FamilyPot?
    func create(name: String, beneficiary: String, key: String) async throws -> FamilyPot
    /// Invites someone by name (the real service sends the link by SMS).
    func invite(name: String, role: PotRole) async throws -> FamilyPot
    func setRole(memberID: String, role: PotRole) async throws -> FamilyPot
    /// Idempotent per `key`. The caller takes the money out of the member's own balance first.
    func contribute(_ money: Money, memberID: String, key: String) async throws -> FamilyPot
    /// Sends from the pot to the beneficiary. Only members who may withdraw.
    func payOut(_ money: Money, memberID: String, key: String) async throws -> FamilyPot
}

public actor StubFamilyPotClient: FamilyPotClient {
    public static let currentMemberID = "me"
    private var current: FamilyPot?
    private var applied: Set<String> = []
    private let gate: AccountGate

    public init(seed: FamilyPot? = nil, gate: AccountGate = AccountGate()) {
        current = seed
        self.gate = gate
    }

    /// A pot with a few weeks of history, for the demo build.
    public static func demoPot(now: Date = .now) -> FamilyPot {
        FamilyPot(
            id: "pot-1", name: "Mom's care", beneficiaryName: "Mom", balance: .eur(35_000),
            members: [
                PotMember(id: currentMemberID, name: "You", role: .owner),
                PotMember(id: "sara", name: "Sara", role: .contributor),
                PotMember(id: "dawit", name: "Dawit", role: .withdrawer),
            ],
            entries: [
                PotEntry(id: "e3", kind: .payout, memberName: "Dawit", money: .eur(15_000), date: now.addingTimeInterval(-5 * 86_400)),
                PotEntry(id: "e2", kind: .contribution, memberName: "Sara", money: .eur(20_000), date: now.addingTimeInterval(-9 * 86_400)),
                PotEntry(id: "e1", kind: .contribution, memberName: "You", money: .eur(30_000), date: now.addingTimeInterval(-12 * 86_400)),
            ],
            inviteLink: "https://borderless.app/pot/mom-care")
    }

    public func pot() async throws -> FamilyPot? { current }

    public func create(name: String, beneficiary: String, key: String) async throws -> FamilyPot {
        if let current { return current }
        let pot = FamilyPot(
            id: "pot-\(key.prefix(6))", name: name, beneficiaryName: beneficiary, balance: .eur(0),
            members: [PotMember(id: Self.currentMemberID, name: "You", role: .owner)], entries: [],
            inviteLink: "https://borderless.app/pot/\(key.prefix(8).lowercased())")
        current = pot
        return pot
    }

    private func member(_ id: String) throws -> (pot: FamilyPot, member: PotMember) {
        guard let pot = current else { throw PotError.notFound }
        guard let member = pot.members.first(where: { $0.id == id }) else { throw PotError.notAllowed }
        return (pot, member)
    }

    public func invite(name: String, role: PotRole) async throws -> FamilyPot {
        var (pot, me) = try member(Self.currentMemberID)
        guard me.role.canManageMembers else { throw PotError.notAllowed }
        pot.members.append(PotMember(id: "m\(pot.members.count + 1)", name: name, role: role == .owner ? .contributor : role))
        current = pot
        return pot
    }

    public func setRole(memberID: String, role: PotRole) async throws -> FamilyPot {
        var (pot, me) = try member(Self.currentMemberID)
        guard me.role.canManageMembers, role != .owner, let index = pot.members.firstIndex(where: { $0.id == memberID }), pot.members[index].role != .owner else { throw PotError.notAllowed }
        pot.members[index].role = role
        current = pot
        return pot
    }

    public func contribute(_ money: Money, memberID: String, key: String) async throws -> FamilyPot {
        if await gate.isFrozen { throw PotError.notAllowed }
        var (pot, who) = try member(memberID)
        guard who.role.canContribute else { throw PotError.notAllowed }
        guard !applied.contains(key) else { return pot }
        applied.insert(key)
        pot.balance = .eur(pot.balance.minorUnits + money.minorUnits)
        pot.entries.insert(PotEntry(id: key, kind: .contribution, memberName: who.name, money: money, date: .now), at: 0)
        current = pot
        return pot
    }

    public func payOut(_ money: Money, memberID: String, key: String) async throws -> FamilyPot {
        if await gate.isFrozen { throw PotError.notAllowed }
        var (pot, who) = try member(memberID)
        guard who.role.canWithdraw else { throw PotError.notAllowed }
        guard !applied.contains(key) else { return pot }
        guard money.minorUnits <= pot.balance.minorUnits else { throw PotError.insufficientFunds }
        applied.insert(key)
        pot.balance = .eur(pot.balance.minorUnits - money.minorUnits)
        pot.entries.insert(PotEntry(id: key, kind: .payout, memberName: who.name, money: money, date: .now), at: 0)
        current = pot
        return pot
    }
}
