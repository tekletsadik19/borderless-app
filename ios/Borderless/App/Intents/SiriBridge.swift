import BorderlessNetworking
import Foundation

/// What Siri, Spotlight or Shortcuts asked the app to open. The intents only
/// ever *open* a flow: moving money still goes through Review and Face ID.
enum SiriRequest: Equatable, Hashable, Sendable {
    /// With an amount, the app goes on to Review once the rate is in; without,
    /// it stops at the amount screen.
    case send(recipientID: String, amount: SiriAmount? = nil)
    case addMoney
    case rateAlerts
}

/// How much Siri or a Shortcut asked to send. Kept in minor units, like every
/// amount in the app; `text` is what the Send flow's keypad would have typed.
struct SiriAmount: Equatable, Hashable, Sendable {
    let minorUnits: Int64
    let currency: Currency

    /// Nil for anything that isn't a sensible positive amount.
    init?(amount: Double, currency: Currency) {
        guard amount.isFinite, amount > 0, amount <= 1_000_000 else { return nil }
        let minor = Int64((amount * 100).rounded())
        guard minor > 0 else { return nil }
        self.minorUnits = minor
        self.currency = currency
    }

    var text: String {
        let (whole, cents) = minorUnits.quotientAndRemainder(dividingBy: 100)
        return cents == 0 ? "\(whole)" : String(format: "%lld.%02lld", whole, cents)
    }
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

    /// Savings balance for a voice answer. Nil with no signed-in session, so
    /// a locked or signed-out app never speaks a balance.
    func savingsBalance() async -> Money? {
        guard let model, await model.hasSessionForSystem() else { return nil }
        return try? await model.send.savingsClient.overview().balance
    }
}
