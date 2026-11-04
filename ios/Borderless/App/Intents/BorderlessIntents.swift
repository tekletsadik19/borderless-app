import AppIntents
import BorderlessNetworking
import Foundation

/// Opens Review for an amount to someone you've saved. Siri never completes a
/// transfer on its own: the final tap and Face ID stay in the app, so this is
/// only a shortcut to the front of the flow.
struct SendMoneyIntent: AppIntent {
    static let title: LocalizedStringResource = "Send money"
    static let description = IntentDescription("Send money, pay, or transfer an amount in euros, dollars, pounds or kronor to a saved recipient such as family or a friend in Ethiopia. Opens the review screen; you confirm with Face ID.")
    static let openAppWhenRun = true
    static let authenticationPolicy: IntentAuthenticationPolicy = .requiresAuthentication

    @Parameter(
        title: "Recipient",
        requestValueDialog: "Who do you want to send money to?",
        requestDisambiguationDialog: "Which recipient?"
    )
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
    static let description = IntentDescription("Add money, top up, fund or deposit into your Borderless balance from your bank or card.")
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
    static let description = IntentDescription("Set or review rate alerts: get notified when the euro, dollar or another currency reaches the birr exchange rate you want.")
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
    static let description = IntentDescription("Hear today's exchange rate from euros, dollars, pounds or kronor to Ethiopian birr: how many birr you get right now.")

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

/// Speaks the Savings balance without opening the app. It is private, so it
/// runs only on an unlocked device and says nothing when signed out.
struct SavingsBalanceIntent: AppIntent {
    static let title: LocalizedStringResource = "Savings balance"
    static let description = IntentDescription("Hear your Savings balance: how much money you have saved or set aside in Borderless Savings.")
    static let authenticationPolicy: IntentAuthenticationPolicy = .requiresAuthentication

    @MainActor
    func perform() async throws -> some IntentResult & ProvidesDialog {
        guard let balance = await SiriBridge.shared.savingsBalance() else {
            return .result(dialog: "I couldn't get your Savings balance. Open Borderless and try again.")
        }
        let figure = balance.majorUnits.formatted(.currency(code: balance.currency))
        return .result(dialog: "You have \(figure) in Savings.")
    }
}

struct BorderlessShortcuts: AppShortcutsProvider {
    static var appShortcuts: [AppShortcut] {
        AppShortcut(
            intent: SendMoneyIntent(),
            phrases: [
                "Send money with \(.applicationName)",
                "Send money using \(.applicationName)",
                "Send money in \(.applicationName)",
                "Send money to \(\.$recipient) with \(.applicationName)",
                "Send money to \(\.$recipient) using \(.applicationName)",
                "Send money to \(\.$recipient) in \(.applicationName)",
                "Send \(\.$recipient) money with \(.applicationName)",
                "Send \(\.$recipient) money using \(.applicationName)",
                "Send \(\.$recipient) money in \(.applicationName)",
            ],
            shortTitle: "Send money",
            systemImageName: "paperplane.fill"
        )
        AppShortcut(
            intent: AddMoneyIntent(),
            phrases: ["Add money with \(.applicationName)", "Top up \(.applicationName)", "Deposit into \(.applicationName)", "Fund my \(.applicationName) balance"],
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
            intent: SavingsBalanceIntent(),
            phrases: [
                "What's my Savings balance in \(.applicationName)",
                "How much is in Savings in \(.applicationName)",
                "How much have I saved with \(.applicationName)",
            ],
            shortTitle: "Savings balance",
            systemImageName: "banknote"
        )
        AppShortcut(
            intent: OpenRateAlertsIntent(),
            phrases: ["Open rate alerts in \(.applicationName)"],
            shortTitle: "Rate alerts",
            systemImageName: "bell.badge"
        )
    }
}
