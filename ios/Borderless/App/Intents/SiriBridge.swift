import BorderlessNetworking
import Foundation

/// What Siri, Spotlight or Shortcuts asked the app to open. The intents only
/// ever *open* a flow: moving money still goes through Review and Face ID.
enum SiriRequest: Equatable, Hashable, Sendable {
    case send(recipientID: String)
    case addMoney
    case rateAlerts
}

/// The seam between App Intents and the app. The system can run an intent
/// or a recipient lookup in a process that was launched just for it, before
/// any view exists, so the model is attached in `BorderlessApp.init` and a
/// request that arrives earlier than that waits here.
@MainActor
final class SiriBridge {
    static let shared = SiriBridge()

    private weak var model: AppModel?
    private var queued: SiriRequest?

    func attach(_ model: AppModel) {
        self.model = model
        if let queued {
            model.pendingSiriRequest = queued
            self.queued = nil
        }
    }

    func open(_ request: SiriRequest) {
        if let model { model.pendingSiriRequest = request } else { queued = request }
    }

    func recipients() async -> [Recipient] {
        await model?.recipientsForSystem() ?? []
    }

    /// The live rate to birr, from the same client the Send flow quotes with.
    func rate(for currency: Currency) async -> Double? {
        guard let client = model?.send.quotesClient else { return nil }
        return try? await client.getQuote(send: Money(minorUnits: 10_000, currency: currency.code)).rate
    }
}
