import AppIntents
import Foundation

/// Hands a button press on the Live Activity to the app. The press runs in the
/// app's own process, which the system may have to start just for it, so a
/// request that arrives before the app has attached its handler waits here.
@MainActor
final class TransferActionBridge {
    static let shared = TransferActionBridge()

    private var cancelHandler: (@MainActor (String) async -> Bool)?

    func attach(cancel: @escaping @MainActor (String) async -> Bool) {
        cancelHandler = cancel
    }

    /// True when the transfer was stopped.
    func cancel(transferID: String) async -> Bool {
        // The app may still be starting: give it a few seconds to attach.
        for _ in 0..<50 where cancelHandler == nil { try? await Task.sleep(for: .milliseconds(100)) }
        guard let cancelHandler else { return false }
        return await cancelHandler(transferID)
    }
}

/// The Cancel button on a transfer's Live Activity. Stops a transfer that has
/// not been paid out and returns the money; the phone has to be unlocked first.
struct CancelTransferIntent: LiveActivityIntent {
    static let title: LocalizedStringResource = "Cancel transfer"
    static let description = IntentDescription("Stop a transfer that hasn't been paid out yet.")
    static let authenticationPolicy: IntentAuthenticationPolicy = .requiresAuthentication

    @Parameter(title: "Transfer")
    var transferID: String

    init() {}

    init(transferID: String) {
        self.transferID = transferID
    }

    @MainActor
    func perform() async throws -> some IntentResult {
        _ = await TransferActionBridge.shared.cancel(transferID: transferID)
        return .result()
    }
}
