import BorderlessNetworking
import Foundation
import Observation

/// Add money: pick a currency, an amount and how to pay; see every cost;
/// confirm. The reference is kept until the top-up lands, so a retry after a
/// dropped connection can never credit twice.
@MainActor
@Observable
final class AddMoneyViewModel {
    enum Phase: Equatable { case editing, processing, done(Receipt) }

    struct Receipt: Equatable {
        let credited: Money
        let balance: Money
        let reference: String
        let method: TopUpMethod
    }

    enum Limit: Equatable { case none, tooSmall(Money), tooLarge(Money) }

    private let client: any WalletClient
    private let balances: @MainActor () -> [Balance]
    private let reload: @MainActor () async -> Void
    private var reference: String?

    var currency: Currency { didSet { reference = nil } }
    var method: TopUpMethod = .bank { didSet { reference = nil } }
    private(set) var entry = AmountEntry() { didSet { reference = nil } }
    private(set) var phase: Phase = .editing
    private(set) var failed = false

    init(client: any WalletClient, currency: Currency, balances: @escaping @MainActor () -> [Balance], reload: @escaping @MainActor () async -> Void) {
        self.client = client
        self.currency = currency
        self.balances = balances
        self.reload = reload
    }

    var amount: Money? { entry.money(in: currency) }
    var quote: TopUpQuote? { amount.map { TopUp.quote(amount: $0, method: method) } }
    var held: Int64 { balances().balance(in: currency) }
    func balanceOf(_ currency: Currency) -> Int64 { balances().balance(in: currency) }

    var limit: Limit {
        guard let amount else { return .none }
        if amount.minorUnits < TopUp.minimum(for: currency) { return .tooSmall(currency.money(TopUp.minimum(for: currency))) }
        if amount.minorUnits > TopUp.maximum(for: currency) { return .tooLarge(currency.money(TopUp.maximum(for: currency))) }
        return .none
    }

    var canSubmit: Bool { quote != nil && limit == .none && phase == .editing }

    func digit(_ digit: Int) { entry.digit(digit) }
    func decimal() { entry.decimal() }
    func delete() { entry.delete() }
    /// A quick amount: replaces whatever was typed with this whole number.
    func setAmount(_ whole: Int) {
        entry.clear()
        for character in String(whole) { if let digit = character.wholeNumberValue { entry.digit(digit) } }
    }

    func addMore() {
        entry.clear()
        failed = false
        phase = .editing
    }

    func submit() async {
        guard canSubmit, let quote else { return }
        let reference = self.reference ?? UUID().uuidString
        self.reference = reference
        failed = false
        phase = .processing
        do {
            try await client.credit(quote.credited, method: quote.method, reference: reference)
            await reload()
            let balance = (try? await client.balances())?.balance(in: currency) ?? held
            self.reference = nil
            phase = .done(Receipt(credited: quote.credited, balance: currency.money(balance), reference: reference, method: quote.method))
        } catch {
            failed = true
            phase = .editing
        }
    }
}

/// Convert: swap one of your balances for another at the mid-market rate,
/// with the fee and the exact amount shown before you confirm.
@MainActor
@Observable
final class ConvertViewModel {
    enum Phase: Equatable { case editing, processing, done(Receipt) }

    struct Receipt: Equatable {
        let conversion: Conversion
        let reference: String
    }

    private let client: any WalletClient
    private let balances: @MainActor () -> [Balance]
    private let reload: @MainActor () async -> Void
    private var reference: String?

    private(set) var from: Currency { didSet { reference = nil } }
    private(set) var to: Currency { didSet { reference = nil } }
    private(set) var entry = AmountEntry() { didSet { reference = nil } }
    private(set) var phase: Phase = .editing
    private(set) var failed = false

    init(client: any WalletClient, from: Currency, balances: @escaping @MainActor () -> [Balance], reload: @escaping @MainActor () async -> Void) {
        self.client = client
        self.balances = balances
        self.reload = reload
        self.from = from
        self.to = Currency.allCases.first { $0 != from } ?? .usd
    }

    /// Currencies you hold something in, the only ones you can convert from.
    var sources: [Currency] { balances().filter { $0.minorUnits > 0 }.map(\.currency) }
    var targets: [Currency] { Currency.allCases.filter { $0 != from } }
    var held: Int64 { balances().balance(in: from) }
    func balanceOf(_ currency: Currency) -> Int64 { balances().balance(in: currency) }
    var heldTo: Int64 { balances().balance(in: to) }
    var amount: Money? { entry.money(in: from) }
    var conversion: Conversion? { amount.map { Exchange.compute(from: $0, to: to) } }
    var rate: Double { Exchange.rate(from: from, to: to) }
    var isTooSmall: Bool { (amount?.minorUnits ?? Int64.max) < from.minimumSendMinorUnits && amount != nil }
    var isOverBalance: Bool { (amount?.minorUnits ?? 0) > held }
    var canSwap: Bool { heldTo > 0 && phase == .editing }
    var canSubmit: Bool { amount != nil && !isTooSmall && !isOverBalance && phase == .editing }

    func select(from currency: Currency) {
        guard currency != from else { return }
        if to == currency { to = from }
        from = currency
    }

    func select(to currency: Currency) {
        guard currency != from else { return }
        to = currency
    }

    func swap() {
        guard canSwap else { return }
        (from, to) = (to, from)
    }

    func digit(_ digit: Int) { entry.digit(digit) }
    func decimal() { entry.decimal() }
    func delete() { entry.delete() }

    func convertMore() {
        entry.clear()
        failed = false
        phase = .editing
    }

    func submit() async {
        guard canSubmit, let conversion else { return }
        let reference = self.reference ?? UUID().uuidString
        self.reference = reference
        failed = false
        phase = .processing
        do {
            try await client.convert(from: conversion.from, to: conversion.to, reference: reference)
            await reload()
            self.reference = nil
            phase = .done(Receipt(conversion: conversion, reference: reference))
        } catch {
            failed = true
            phase = .editing
        }
    }
}
