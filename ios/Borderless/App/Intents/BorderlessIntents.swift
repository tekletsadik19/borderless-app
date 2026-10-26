import AppIntents
import BorderlessNetworking
import Foundation

/// Opens Review for an amount to someone you've saved. Siri never completes a
/// transfer on its own: the final tap and Face ID stay in the app, so this is
/// only a shortcut to the front of the flow.
struct SendMoneyIntent: AppIntent {
    static let title: LocalizedStringResource = "Send money"
    static let description = IntentDescription("Start a transfer of an amount to someone you've saved.")
    static let openAppWhenRun = true
    static let authenticationPolicy: IntentAuthenticationPolicy = .requiresAuthentication

    @Parameter(title: "Recipient", requestValueDialog: "Who do you want to send money to?")
    var recipient: RecipientEntity

    // Spoken phrases can't hold a free number, so Siri asks for it, and the
    // answer ("fifty dollars") is read for its number and currency together.
    @Parameter(title: "Amount", requestValueDialog: "How much do you want to send? For example, 50 euros.")
    var amount: AmountEntity

    static var parameterSummary: some ParameterSummary {
        Summary("Send \(\.$amount) to \(\.$recipient)")
    }

    @MainActor
    func perform() async throws -> some IntentResult {
        SiriBridge.shared.open(.send(recipientID: recipient.id, amount: amount.amount))
        return .result()
    }
}

struct AddMoneyIntent: AppIntent {
    static let title: LocalizedStringResource = "Add money"
    static let description = IntentDescription("Top up your Borderless balance.")
    static let openAppWhenRun = true
    static let authenticationPolicy: IntentAuthenticationPolicy = .requiresAuthentication

    @MainActor
    func perform() async throws -> some IntentResult {
        SiriBridge.shared.open(.addMoney)
        return .result()
    }
}

struct OpenRateAlertsIntent: AppIntent {
    static let title: LocalizedStringResource = "Open rate alerts"
    static let description = IntentDescription("See and set alerts for when the exchange rate reaches a number you want.")
    static let openAppWhenRun = true
    static let authenticationPolicy: IntentAuthenticationPolicy = .requiresAuthentication

    @MainActor
    func perform() async throws -> some IntentResult {
        SiriBridge.shared.open(.rateAlerts)
        return .result()
    }
}

/// The currencies a sender can hold, as Siri and Shortcuts offer them.
enum RateCurrency: String, AppEnum {
    case eur, usd, gbp, sek, nok

    static let typeDisplayRepresentation = TypeDisplayRepresentation(name: "Currency")
    static let caseDisplayRepresentations: [RateCurrency: DisplayRepresentation] = [
        .eur: "Euro", .usd: "US dollar", .gbp: "British pound", .sek: "Swedish krona", .nok: "Norwegian krone",
    ]

    var currency: Currency {
        switch self {
        case .eur: .eur
        case .usd: .usd
        case .gbp: .gbp
        case .sek: .sek
        case .nok: .nok
        }
    }
}

/// Answers by voice without opening the app: the rate is public, so unlike
/// the intents above it needs no unlock.
struct ExchangeRateIntent: AppIntent {
    static let title: LocalizedStringResource = "Exchange rate"
    static let description = IntentDescription("Hear today's rate to Ethiopian birr.")

    @Parameter(title: "Currency", default: .eur)
    var currency: RateCurrency

    static var parameterSummary: some ParameterSummary {
        Summary("Get the \(\.$currency) to birr rate")
    }

    @MainActor
    func perform() async throws -> some IntentResult & ProvidesDialog {
        let code = currency.currency.code
        guard let rate = await SiriBridge.shared.rate(for: currency.currency) else {
            return .result(dialog: "I couldn't get the rate right now. Try again in a moment.")
        }
        let figure = rate.formatted(.number.precision(.fractionLength(0...2)))
        return .result(dialog: "Right now, 1 \(code) is \(figure) birr.")
    }
}

struct BorderlessShortcuts: AppShortcutsProvider {
    static var appShortcuts: [AppShortcut] {
        AppShortcut(
            intent: SendMoneyIntent(),
            phrases: [
                "Send money with \(.applicationName)",
                "Send money to \(\.$recipient) with \(.applicationName)",
                "Send \(\.$recipient) money with \(.applicationName)",
            ],
            shortTitle: "Send money",
            systemImageName: "paperplane.fill"
        )
        AppShortcut(
            intent: AddMoneyIntent(),
            phrases: ["Add money with \(.applicationName)", "Top up \(.applicationName)"],
            shortTitle: "Add money",
            systemImageName: "plus.circle.fill"
        )
        AppShortcut(
            intent: ExchangeRateIntent(),
            phrases: [
                "What's the exchange rate in \(.applicationName)",
                "What's the \(\.$currency) rate in \(.applicationName)",
            ],
            shortTitle: "Exchange rate",
            systemImageName: "chart.line.uptrend.xyaxis"
        )
        AppShortcut(
            intent: OpenRateAlertsIntent(),
            phrases: ["Open rate alerts in \(.applicationName)"],
            shortTitle: "Rate alerts",
            systemImageName: "bell.badge"
        )
    }
}
