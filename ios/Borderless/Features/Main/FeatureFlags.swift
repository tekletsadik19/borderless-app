import BorderlessNetworking
import Foundation

/// What is switched on for this build. Every launch feature ships behind a
/// flag so a partner going live is a config change, not an app release. This
/// is the local stand-in for the Unleash client: same shape, no network.
struct FeatureFlags: Equatable {
    var services: Set<HomeService>
    var holidayCampaigns: Bool
    var referral: Bool
    var wallet: Bool
    /// Billers switched off by their own flag (each goes live with its partner).
    var disabledBillers: Set<String> = []

    /// The simulator-first build shows everything.
    static let allOn = FeatureFlags(services: Set(HomeService.allCases), holidayCampaigns: true, referral: true, wallet: true)

    /// Design review and demos: `-FLAG_OFF bills,familyPot,referral,campaigns,wallet`.
    init(arguments: [String] = ProcessInfo.processInfo.arguments) {
        var flags = Self.allOn
        if let index = arguments.firstIndex(of: "-FLAG_OFF"), arguments.indices.contains(index + 1) {
            for name in arguments[index + 1].split(separator: ",").map(String.init) {
                switch name {
                case "referral": flags.referral = false
                case "campaigns": flags.holidayCampaigns = false
                case "wallet": flags.wallet = false
                case _ where name.hasPrefix("biller."): flags.disabledBillers.insert(String(name.dropFirst(7)))
                default: if let service = HomeService(rawValue: name) { flags.services.remove(service) }
                }
            }
        }
        self = flags
    }

    func isOn(_ biller: Biller) -> Bool { !disabledBillers.contains(biller.id) && !disabledBillers.contains(biller.category.rawValue) }

    init(services: Set<HomeService>, holidayCampaigns: Bool, referral: Bool, wallet: Bool) {
        self.services = services
        self.holidayCampaigns = holidayCampaigns
        self.referral = referral
        self.wallet = wallet
    }
}
