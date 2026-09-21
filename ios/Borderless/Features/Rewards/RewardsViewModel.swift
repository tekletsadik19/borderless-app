import BorderlessNetworking
import Observation

@MainActor @Observable
final class RewardsViewModel {
    enum Phase: Equatable { case loading, loaded, failed }
    private(set) var phase = Phase.loading
    private(set) var info: InviteInfo?
    private(set) var invites: [Invite] = []
    private(set) var summary: RewardsSummary?
    private(set) var rules: RewardRules?
    private let client: any GrowthClient

    init(client: any GrowthClient = StubGrowthClient()) { self.client = client }

    func load() async {
        phase = .loading
        do {
            async let i = client.inviteInfo()
            async let l = client.invites()
            async let s = client.rewards()
            async let r = client.rules()
            (info, invites, summary, rules) = try await (i, l, s, r)
            phase = .loaded
        } catch {
            phase = .failed
        }
    }
}
