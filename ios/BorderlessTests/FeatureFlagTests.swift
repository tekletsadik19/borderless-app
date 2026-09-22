@testable import Borderless
import Testing

struct FeatureFlagTests {

    // MARK: - Local evaluator (launch-argument parsing)

    @Test func allOnByDefault() {
        let flags = FeatureFlags(arguments: [])
        #expect(flags.referral)
        #expect(flags.wallet)
        #expect(flags.holidayCampaigns)
        #expect(flags.services.contains(.rateAlerts))
        #expect(flags.services.contains(.bills))
        #expect(flags.services.contains(.familyPot))
    }

    @Test func flagOffParsing() {
        let flags = FeatureFlags(arguments: ["-FLAG_OFF", "referral,campaigns,wallet"])
        #expect(!flags.referral)
        #expect(!flags.wallet)
        #expect(!flags.holidayCampaigns)
        // Services not mentioned stay on
        #expect(flags.services.contains(.rateAlerts))
        #expect(flags.services.contains(.familyPot))
    }

    @Test func flagOffServices() {
        let flags = FeatureFlags(arguments: ["-FLAG_OFF", "bills,familyPot"])
        #expect(!flags.services.contains(.bills))
        #expect(!flags.services.contains(.familyPot))
        #expect(flags.services.contains(.rateAlerts))
        #expect(flags.services.contains(.recurring))
        #expect(flags.referral)
    }

    @Test func billerFlags() {
        let flags = FeatureFlags(arguments: ["-FLAG_OFF", "biller.medical,biller.eeu"])
        #expect(flags.disabledBillers.contains("medical"))
        #expect(flags.disabledBillers.contains("eeu"))
        // Everything else stays on
        #expect(flags.referral)
        #expect(flags.services.contains(.bills))
    }

    @Test func noFlagOffArgument() {
        let flags = FeatureFlags(arguments: ["some", "other", "arguments"])
        #expect(flags == FeatureFlags.allOn)
    }

    // MARK: - Local FlagEvaluator

    @Test func localEvaluatorAllOn() {
        let evaluator = LocalFlagEvaluator(arguments: [])
        let context = FlagContext()
        #expect(evaluator.isEnabled("referral", context: context))
        #expect(evaluator.isEnabled("wallet", context: context))
        #expect(evaluator.isEnabled("unknownFlag", context: context))
    }

    @Test func localEvaluatorOverrides() {
        let evaluator = LocalFlagEvaluator(arguments: ["-FLAG_OFF", "referral,wallet"])
        let context = FlagContext()
        #expect(!evaluator.isEnabled("referral", context: context))
        #expect(!evaluator.isEnabled("wallet", context: context))
        #expect(evaluator.isEnabled("campaigns", context: context))
    }

    @Test func localEvaluatorWithDirectOverrides() {
        let evaluator = LocalFlagEvaluator(overrides: ["referral": false, "wallet": false])
        let context = FlagContext()
        #expect(!evaluator.isEnabled("referral", context: context))
        #expect(!evaluator.isEnabled("wallet", context: context))
        #expect(evaluator.isEnabled("campaigns", context: context))
    }

    // MARK: - Unleash compiled defaults

    @Test func unleashCompiledDefaults() {
        let defaults = UnleashProxyClient.compiledDefaults
        #expect(defaults["wallet"] == true)
        #expect(defaults["referral"] == true)
        #expect(defaults["campaigns"] == true)
        #expect(defaults["rateAlerts"] == true)
        #expect(defaults["chatPay"] == false)  // not ready for v1
    }

    // MARK: - Unleash resolve

    @Test func unleashResolveWithDefaults() async {
        let client = UnleashProxyClient(
            config: .development,
            defaults: ["wallet": true, "referral": true, "campaigns": false, "rateAlerts": true],
            arguments: []
        )
        let flags = await client.resolve(context: FlagContext())
        #expect(flags.wallet)
        #expect(flags.referral)
        #expect(!flags.holidayCampaigns)
        #expect(flags.services.contains(.rateAlerts))
    }

    @Test func unleashResolveLaunchOverrideWins() async {
        let client = UnleashProxyClient(
            config: .development,
            defaults: ["referral": true],
            arguments: ["-FLAG_OFF", "referral"]
        )
        let flags = await client.resolve(context: FlagContext())
        // Even though the default says true, -FLAG_OFF overrides it
        #expect(!flags.referral)
    }

    @Test func flagContextInitialization() {
        let context = FlagContext(userID: "user-123", sessionID: "sess-456", appVersion: "0.1.0")
        #expect(context.userID == "user-123")
        #expect(context.sessionID == "sess-456")
        #expect(context.appVersion == "0.1.0")
        #expect(context.environment == "development")
    }
}
