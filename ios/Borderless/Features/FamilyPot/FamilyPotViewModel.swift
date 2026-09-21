import BorderlessNetworking
import Foundation
import Observation

@MainActor @Observable
final class FamilyPotViewModel {
    private(set) var pot: FamilyPot?
    private(set) var isLoading = true
    private(set) var message: String?
    private let client: any FamilyPotClient
    private let wallet: any WalletClient
    private let me = StubFamilyPotClient.currentMemberID

    init(client: any FamilyPotClient, wallet: any WalletClient) {
        self.client = client
        self.wallet = wallet
    }

    var myRole: PotRole? { pot?.members.first { $0.id == me }?.role }
    var canWithdraw: Bool { myRole?.canWithdraw ?? false }
    var isOwner: Bool { myRole?.canManageMembers ?? false }

    func load() async {
        pot = try? await client.pot()
        isLoading = false
    }

    func create(name: String, beneficiary: String) async {
        pot = try? await client.create(name: name, beneficiary: beneficiary, key: UUID().uuidString)
    }

    func invite(name: String, role: PotRole) async {
        if let updated = try? await client.invite(name: name, role: role) { pot = updated }
    }

    func setRole(_ member: PotMember, _ role: PotRole) async {
        if let updated = try? await client.setRole(memberID: member.id, role: role) { pot = updated }
    }

    /// The money leaves the member's own balance first; if the pot then refuses, it goes back.
    func contribute(euros: Int64) async -> Bool {
        let money = Money.eur(euros * 100)
        let key = UUID().uuidString
        do { try await wallet.debit(money, reference: "pot-\(key)") } catch { message = String(localized: "We couldn't take that from your balance."); return false }
        do {
            pot = try await client.contribute(money, memberID: me, key: key)
            message = nil
            return true
        } catch {
            try? await wallet.refund(money, reference: "pot-\(key)-back")
            message = String(localized: "The pot didn't get it, so your balance is unchanged.")
            return false
        }
    }

    func payOut(euros: Int64) async -> Bool {
        do {
            pot = try await client.payOut(.eur(euros * 100), memberID: me, key: UUID().uuidString)
            message = nil
            return true
        } catch PotError.insufficientFunds {
            message = String(localized: "The pot doesn't hold that much.")
            return false
        } catch {
            message = String(localized: "You don't have permission to send from this pot.")
            return false
        }
    }
}
