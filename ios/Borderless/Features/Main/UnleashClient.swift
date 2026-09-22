import Foundation

// MARK: - Evaluation protocol

/// Feature-flag evaluation: something that answers "is this flag on for this
/// user context?" The concrete types are `UnleashProxyClient` (production)
/// and `LocalFlagEvaluator` (unit tests, Simulator).
protocol FlagEvaluator: Sendable {
    func isEnabled(_ flag: String, context: FlagContext) -> Bool
    /// Best-effort refresh from the remote source. Implementations that
    /// evaluate locally (launch arguments, test fixtures) do nothing.
    func refresh() async
}

/// Enough to route a per-user or percentage rollout.
struct FlagContext: Equatable, Sendable {
    var userID: String?
    var sessionID: String?
    var appVersion: String?
    var environment: String = "development"
}

// MARK: - Local evaluator (replaces the old FeatureFlags init)

/// The same launch-argument / all-on behavior that existed before Unleash,
/// useful for Simulator builds, design review and unit tests.
struct LocalFlagEvaluator: FlagEvaluator {
    /// Overrides: name → false means "explicitly turned off".
    private let overrides: [String: Bool]

    /// Parse `-FLAG_OFF bills,referral,…` from process arguments.
    init(arguments: [String] = ProcessInfo.processInfo.arguments) {
        var off: [String: Bool] = [:]
        if let index = arguments.firstIndex(of: "-FLAG_OFF"),
           arguments.indices.contains(index + 1) {
            for name in arguments[index + 1].split(separator: ",").map(String.init) {
                off[name] = false
            }
        }
        overrides = off
    }

    init(overrides: [String: Bool]) { self.overrides = overrides }

    func isEnabled(_ flag: String, context: FlagContext) -> Bool {
        overrides[flag] ?? true          // everything is on unless explicitly off
    }

    func refresh() async {}              // nothing to fetch
}

// MARK: - Unleash Proxy client

/// Fetches feature toggles from an Unleash Proxy (or the Unleash Edge
/// endpoint) and caches them to disk for offline evaluation. The cache
/// is a flat JSON dictionary: `{ "flagName": { "enabled": true } }`.
///
/// - Launch is never blocked: the first evaluation uses the cache (or
///   the compiled-in defaults) and the network fetch happens in the
///   background.
/// - `-FLAG_OFF` launch-argument overrides always win, so design review
///   still works even when Unleash returns the flag as enabled.
actor UnleashProxyClient: FlagEvaluator {

    // MARK: Configuration

    struct Config: Sendable {
        let proxyURL: URL
        let clientKey: String
        let refreshInterval: Duration
        let environment: String

        /// Sane defaults for the self-hosted proxy.
        static let development = Config(
            proxyURL: URL(string: "http://localhost:4242/api/frontend")!,
            clientKey: "default:development.unleash-insecure-frontend-api-token",
            refreshInterval: .seconds(60),
            environment: "development"
        )
    }

    // MARK: State

    private let config: Config
    private let launchOverrides: LocalFlagEvaluator
    private var toggles: [String: Toggle] = [:]
    private let cacheURL: URL
    private let defaults: [String: Bool]

    struct Toggle: Codable, Sendable {
        let enabled: Bool
        var variant: String?
    }

    // MARK: Init

    init(
        config: Config = .development,
        defaults: [String: Bool] = UnleashProxyClient.compiledDefaults,
        arguments: [String] = ProcessInfo.processInfo.arguments
    ) {
        self.config = config
        self.defaults = defaults
        launchOverrides = LocalFlagEvaluator(arguments: arguments)

        let cacheDir = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first!
            .appendingPathComponent("Borderless", isDirectory: true)
        cacheURL = cacheDir.appendingPathComponent("unleash_toggles.json")

        // Load cache synchronously so the first evaluation is fast.
        if let data = try? Data(contentsOf: cacheURL),
           let cached = try? JSONDecoder().decode([String: Toggle].self, from: data) {
            toggles = cached
        }
    }

    // MARK: Compiled-in defaults

    /// Every flag the app knows about, with its "if the server is unreachable" default.
    static let compiledDefaults: [String: Bool] = [
        "wallet": true,
        "referral": true,
        "campaigns": true,
        "bills": true,
        "familyPot": true,
        "recurring": true,
        "rateAlerts": true,
        "split": true,
        "chatPay": false,        // not ready for v1
    ]

    // MARK: FlagEvaluator

    nonisolated func isEnabled(_ flag: String, context: FlagContext) -> Bool {
        // Launch-argument overrides always win.
        if launchOverrides.isEnabled(flag, context: context) == false { return false }
        // Then check what we fetched / cached.
        // NOTE: accessing `toggles` from a nonisolated context isn't safe;
        // callers should use the synchronous snapshot via `FeatureFlags` which
        // copies the resolved values on the main actor after `refresh()`.
        return defaults[flag] ?? true
    }

    func isEnabledIsolated(_ flag: String, context: FlagContext) -> Bool {
        if launchOverrides.isEnabled(flag, context: context) == false { return false }
        if let toggle = toggles[flag] { return toggle.enabled }
        return defaults[flag] ?? true
    }

    /// Fetch toggles from the Unleash Proxy and update the cache.
    func refresh() async {
        var request = URLRequest(url: config.proxyURL)
        request.setValue(config.clientKey, forHTTPHeaderField: "Authorization")
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        request.timeoutInterval = 10

        do {
            let (data, response) = try await URLSession.shared.data(for: request)
            guard let http = response as? HTTPURLResponse, (200..<300).contains(http.statusCode) else { return }
            let body = try JSONDecoder().decode(ProxyResponse.self, from: data)
            var fresh: [String: Toggle] = [:]
            for toggle in body.toggles {
                fresh[toggle.name] = Toggle(enabled: toggle.enabled, variant: toggle.variant?.name)
            }
            toggles = fresh
            persistCache()
        } catch {
            // Network failure is fine: we keep the previous cache.
        }
    }

    /// Resolve all known flags into a `FeatureFlags` snapshot for the UI.
    func resolve(context: FlagContext) -> FeatureFlags {
        var services = Set<HomeService>()
        for service in HomeService.allCases {
            if isEnabledIsolated(service.rawValue, context: context) {
                services.insert(service)
            }
        }

        // Biller-level flags: "biller.<id>" or "biller.<category>"
        var disabledBillers = Set<String>()
        for (key, toggle) in toggles where key.hasPrefix("biller.") && !toggle.enabled {
            disabledBillers.insert(String(key.dropFirst(7)))
        }

        return FeatureFlags(
            services: services,
            holidayCampaigns: isEnabledIsolated("campaigns", context: context),
            referral: isEnabledIsolated("referral", context: context),
            wallet: isEnabledIsolated("wallet", context: context),
            disabledBillers: disabledBillers
        )
    }

    // MARK: Cache persistence

    private func persistCache() {
        let dir = cacheURL.deletingLastPathComponent()
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        if let data = try? JSONEncoder().encode(toggles) {
            try? data.write(to: cacheURL, options: .atomic)
        }
    }

    // MARK: Proxy response model

    private struct ProxyResponse: Decodable {
        let toggles: [ProxyToggle]
    }

    private struct ProxyToggle: Decodable {
        let name: String
        let enabled: Bool
        let variant: ProxyVariant?
    }

    private struct ProxyVariant: Decodable {
        let name: String
    }
}
