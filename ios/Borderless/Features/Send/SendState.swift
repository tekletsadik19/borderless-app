import BorderlessNetworking
import Foundation

/// Everything the Send flow renders, changed only by `SendState.reduce`.
///
/// amount -> recipient (pick or add) -> details (purpose, how to pay) -> review (rate locked 15 min) -> tracking
struct SendState: Equatable {
    enum Step: Equatable { case amount, recipients, addRecipient, details, review, tracking }

    enum Failure: Equatable {
        case amountTooSmall, quoteExpired, network, nameNotFound, nameMismatch, cancelTooLate
    }

    struct Draft: Equatable {
        enum NameCheck: Equatable { case idle, checking, found(String), notFound }

        var rail: PayoutRail = .telebirr
        var reference = ""
        var displayName = ""
        var nameCheck: NameCheck = .idle

        var resolvedName: String? {
            if case .found(let name) = nameCheck { name } else { nil }
        }
        var canSave: Bool { resolvedName != nil && !displayName.trimmingCharacters(in: .whitespaces).isEmpty }
    }

    static let maxIntegerDigits = 5
    static let referenceMinDigits = 9

    var step: Step = .amount
    /// The currency the money leaves in: any wallet balance, or EUR from the bank.
    var currency: Currency = .eur
    var balances: [Balance] = []
    var amountText = ""
    var quote: Quote?
    var quoteSeq = 0
    var isQuoting = false
    var recipients: [Recipient] = []
    var recipientsLoaded = false
    /// False until the wallet has answered at least once, so Home can tell
    /// "still loading" apart from "genuinely holds nothing".
    var balancesLoaded = false
    var isLoadingRecipients = false
    var draft = Draft()
    var selected: Recipient?
    var purpose: TransferPurpose?
    /// Nil until the sender picks; `effectivePayIn` fills in the sensible default.
    var payIn: PayInMethod?
    /// Names the sender has already sent to, so a first transfer gets extra care.
    var sentBefore: Set<String> = []
    var acknowledgedRisk = false
    /// Chosen on Home: Continue skips the recipient list and locks the rate for them.
    var preferred: Recipient?
    var lockedQuote: Quote?
    var lockedAt: Date?
    var idempotencyKey = ""
    var transfer: Transfer?
    var isBusy = false
    var failure: Failure?

    /// The typed amount in minor units, or nil when empty/invalid.
    var sendAmount: Money? {
        guard !amountText.isEmpty, let value = Decimal(string: amountText, locale: Locale(identifier: "en_US_POSIX")) else { return nil }
        let cents = NSDecimalNumber(decimal: value * 100).rounding(accordingToBehavior: nil).int64Value
        return cents > 0 ? currency.money(cents) : nil
    }

    var isAmountValid: Bool { (sendAmount?.minorUnits ?? 0) >= currency.minimumSendMinorUnits }

    /// The wallet balance covers the amount, so the transfer is paid from it.
    /// Otherwise EUR is paid by bank transfer (SEPA Instant); other currencies
    /// can only be sent from a balance.
    var paysFromBalance: Bool { balances.balance(in: currency) >= (sendAmount?.minorUnits ?? 0) && balances.balance(in: currency) > 0 }
    var canFund: Bool { currency == .eur || paysFromBalance }
    var canContinueFromAmount: Bool { isAmountValid && quote?.send == sendAmount && !isQuoting && canFund }

    /// What to pay with: the balance when it covers the amount, else the bank.
    var availablePayIns: [PayInMethod] {
        var list: [PayInMethod] = []
        if paysFromBalance { list.append(.wallet) }
        if currency == .eur { list += [.bank, .card] }
        return list
    }

    var effectivePayIn: PayInMethod? {
        if let payIn, availablePayIns.contains(payIn) { return payIn }
        return availablePayIns.first
    }

    /// Card carries a fee on top of what is sent.
    var payInFee: Money? {
        guard let quote = lockedQuote ?? quote, let method = effectivePayIn, method.feeRate > 0 else { return nil }
        return method.fee(on: quote.send)
    }

    /// Why this transfer deserves a second look. Specific reasons, not a generic warning.
    enum RiskReason: Equatable { case firstTime, large }

    static let largeTransferEuro: Int64 = 100_000

    var riskReasons: [RiskReason] {
        guard let recipient = selected, let amount = (lockedQuote ?? quote)?.send else { return [] }
        var reasons: [RiskReason] = []
        if !sentBefore.contains(recipient.displayName) { reasons.append(.firstTime) }
        if amount.euroMinorUnits() >= Self.largeTransferEuro { reasons.append(.large) }
        return reasons
    }

    /// Sending needs a purpose, a way to pay, and, when something looks risky, a tick.
    var canConfirm: Bool {
        purpose != nil && effectivePayIn != nil && (riskReasons.isEmpty || acknowledgedRisk)
    }

    func lockRemaining(now: Date) -> Duration {
        guard let locked = lockedQuote, let at = lockedAt else { return .zero }
        return max(.zero, locked.validFor - .seconds(now.timeIntervalSince(at)))
    }
}

enum SendAction: Equatable {
    case amountDigit(Int)
    case amountDecimal
    case amountDelete
    case quoteLoaded(Result<Quote, QuoteError>, seq: Int)
    case continueFromAmount
    case sourceSelected(Currency)
    case purposeSelected(TransferPurpose)
    case payInSelected(PayInMethod)
    case continueFromDetails
    case acknowledgeRisk(Bool)
    case sentBeforeLoaded(Set<String>)
    case cancelTransfer
    case transferCancelled(Result<Transfer, TransferError>)
    case balancesLoaded([Balance])
    case preferRecipient(Recipient?)
    case recipientsLoaded(Result<[Recipient], RecipientError>)
    case selectRecipient(Recipient)
    case addRecipientTapped
    case railSelected(PayoutRail)
    case referenceChanged(String)
    case nameChecked(Result<String?, RecipientError>, reference: String)
    case displayNameChanged(String)
    case saveRecipient
    case recipientAdded(Result<Recipient, RecipientError>)
    case rateLocked(Result<Quote, QuoteError>, at: Date)
    case confirmSend
    case transferCreated(Result<Transfer, TransferError>)
    case transferUpdated(Transfer)
    case back
}

enum SendEffect: Equatable {
    case fetchQuote(Money, seq: Int)
    case loadRecipients
    case checkName(PayoutRail, reference: String)
    case addRecipient(PayoutRail, reference: String, displayName: String, resolvedName: String)
    case lockRate(quoteID: String)
    case createTransfer(key: String, quote: Quote, recipient: Recipient, purpose: TransferPurpose, payIn: PayInMethod)
    case cancel(Transfer)
    case track(Transfer)
}

extension SendState {
    static func reduce(_ state: inout SendState, _ action: SendAction, newKey: () -> String = { UUID().uuidString }) -> SendEffect? {
        switch action {
        case .amountDigit(let digit):
            guard state.step == .amount, (0...9).contains(digit), !state.isBusy else { return nil }
            return editAmount(&state) { text in
                let parts = text.split(separator: ".", omittingEmptySubsequences: false)
                if parts.count == 2 {
                    guard parts[1].count < 2 else { return text }
                    return text + String(digit)
                }
                if text == "0" { return String(digit) }
                guard text.count < maxIntegerDigits else { return text }
                return text + String(digit)
            }

        case .amountDecimal:
            guard state.step == .amount else { return nil }
            return editAmount(&state) { text in
                if text.contains(".") { return text }
                return text.isEmpty ? "0." : text + "."
            }

        case .amountDelete:
            guard state.step == .amount else { return nil }
            return editAmount(&state) { String($0.dropLast()) }

        case .quoteLoaded(.success(let quote), let seq):
            guard seq == state.quoteSeq else { return nil }
            state.isQuoting = false
            state.quote = quote
            state.failure = nil

        case .quoteLoaded(.failure(let error), let seq):
            guard seq == state.quoteSeq else { return nil }
            state.isQuoting = false
            state.quote = nil
            state.failure = error == .amountTooSmall ? .amountTooSmall : .network

        case .continueFromAmount:
            guard state.step == .amount, state.canContinueFromAmount else { return nil }
            state.step = .recipients
            state.failure = nil
            if let preferred = state.preferred { return lock(&state, recipient: preferred, newKey: newKey) }
            guard !state.recipientsLoaded else { return nil }
            state.isLoadingRecipients = true
            return .loadRecipients

        case .balancesLoaded(let list):
            state.balances = list
            state.balancesLoaded = true

        case .purposeSelected(let purpose):
            guard state.step == .details else { return nil }
            state.purpose = purpose

        case .payInSelected(let method):
            guard state.step == .details, state.availablePayIns.contains(method) else { return nil }
            state.payIn = method

        case .continueFromDetails:
            guard state.step == .details, state.purpose != nil, state.effectivePayIn != nil else { return nil }
            state.failure = nil
            state.step = .review

        case .acknowledgeRisk(let value):
            guard state.step == .review else { return nil }
            state.acknowledgedRisk = value

        case .sentBeforeLoaded(let names):
            state.sentBefore = names

        case .cancelTransfer:
            guard state.step == .tracking, !state.isBusy, let transfer = state.transfer, transfer.status.canCancel else { return nil }
            state.isBusy = true
            state.failure = nil
            return .cancel(transfer)

        case .transferCancelled(.success(let transfer)):
            state.isBusy = false
            state.transfer = transfer

        case .transferCancelled(.failure(let error)):
            state.isBusy = false
            state.failure = error == .tooLate ? .cancelTooLate : .network

        case .sourceSelected(let currency):
            guard state.step == .amount, currency != state.currency else { return nil }
            state.currency = currency
            state.failure = nil
            state.quoteSeq += 1
            state.quote = nil
            guard let send = state.sendAmount, state.isAmountValid else {
                state.isQuoting = false
                state.failure = state.sendAmount == nil ? nil : .amountTooSmall
                return nil
            }
            state.isQuoting = true
            return .fetchQuote(send, seq: state.quoteSeq)

        case .preferRecipient(let recipient):
            guard state.step == .amount else { return nil }
            state.preferred = recipient

        case .recipientsLoaded(.success(let list)):
            state.isLoadingRecipients = false
            state.recipientsLoaded = true
            state.recipients = list

        case .recipientsLoaded(.failure):
            state.isLoadingRecipients = false
            state.failure = .network

        case .selectRecipient(let recipient):
            return lock(&state, recipient: recipient, newKey: newKey)

        case .addRecipientTapped:
            guard state.step == .recipients else { return nil }
            state.draft = Draft()
            state.failure = nil
            state.step = .addRecipient

        case .railSelected(let rail):
            state.draft.rail = rail
            state.draft.nameCheck = .idle
            state.failure = nil
            return checkNameIfReady(&state)

        case .referenceChanged(let value):
            state.draft.reference = String(value.filter { $0.isASCII && $0.isNumber }.prefix(15))
            state.draft.nameCheck = .idle
            state.failure = nil
            return checkNameIfReady(&state)

        case .nameChecked(.success(let name), let reference):
            guard reference == state.draft.reference else { return nil }
            state.draft.nameCheck = name.map(Draft.NameCheck.found) ?? .notFound
            state.failure = name == nil ? .nameNotFound : nil

        case .nameChecked(.failure, let reference):
            guard reference == state.draft.reference else { return nil }
            state.draft.nameCheck = .idle
            state.failure = .network

        case .displayNameChanged(let value):
            state.draft.displayName = String(value.prefix(40))

        case .saveRecipient:
            guard state.step == .addRecipient, state.draft.canSave, !state.isBusy, let resolved = state.draft.resolvedName else { return nil }
            state.isBusy = true
            state.failure = nil
            return .addRecipient(
                state.draft.rail, reference: state.draft.reference,
                displayName: state.draft.displayName.trimmingCharacters(in: .whitespaces), resolvedName: resolved
            )

        case .recipientAdded(.success(let recipient)):
            state.isBusy = false
            state.recipients.append(recipient)
            return lock(&state, recipient: recipient, newKey: newKey)

        case .recipientAdded(.failure(let error)):
            state.isBusy = false
            state.failure = error == .nameMismatch ? .nameMismatch : .network

        case .rateLocked(.success(let quote), let date):
            state.isBusy = false
            state.lockedQuote = quote
            state.lockedAt = date
            state.acknowledgedRisk = false
            state.step = .details

        case .rateLocked(.failure(let error), _):
            state.isBusy = false
            state.selected = nil
            state.step = .amount
            state.quote = nil
            state.failure = error == .expired ? .quoteExpired : .network
            // The rate lapsed: fetch a fresh one for the same amount.
            if let send = state.sendAmount, state.isAmountValid {
                state.quoteSeq += 1
                state.isQuoting = true
                return .fetchQuote(send, seq: state.quoteSeq)
            }

        case .confirmSend:
            guard state.step == .review, !state.isBusy, state.canConfirm,
                  let quote = state.lockedQuote, let recipient = state.selected,
                  let purpose = state.purpose, let payIn = state.effectivePayIn else { return nil }
            state.isBusy = true
            state.failure = nil
            return .createTransfer(key: state.idempotencyKey, quote: quote, recipient: recipient, purpose: purpose, payIn: payIn)

        case .transferCreated(.success(let transfer)):
            state.isBusy = false
            state.transfer = transfer
            state.step = .tracking
            return .track(transfer)

        case .transferCreated(.failure(let error)):
            state.isBusy = false
            state.failure = error == .quoteExpired ? .quoteExpired : .network

        case .transferUpdated(let transfer):
            guard state.transfer?.id == transfer.id else { return nil }
            state.transfer = transfer
            if transfer.status == .completed { state.sentBefore.insert(transfer.recipientName) }

        case .back:
            guard !state.isBusy else { return nil }
            state.failure = nil
            switch state.step {
            case .recipients: state.step = .amount
            case .addRecipient: state.step = .recipients
            case .details:
                state.selected = nil
                state.lockedQuote = nil
                state.step = .recipients
            case .review:
                state.acknowledgedRisk = false
                state.step = .details
            default: return nil
            }
        }
        return nil
    }

    // MARK: helpers

    private static func editAmount(_ state: inout SendState, _ edit: (String) -> String) -> SendEffect? {
        let updated = edit(state.amountText)
        guard updated != state.amountText else { return nil }
        state.amountText = updated
        state.failure = nil
        state.quoteSeq += 1
        guard let send = state.sendAmount, state.isAmountValid else {
            state.quote = nil
            state.isQuoting = false
            state.failure = state.sendAmount == nil ? nil : .amountTooSmall
            return nil
        }
        state.isQuoting = true
        return .fetchQuote(send, seq: state.quoteSeq)
    }

    private static func lock(_ state: inout SendState, recipient: Recipient, newKey: () -> String) -> SendEffect? {
        guard state.step == .recipients || state.step == .addRecipient, !state.isBusy, let quote = state.quote else { return nil }
        state.selected = recipient
        state.idempotencyKey = newKey()
        state.isBusy = true
        state.failure = nil
        return .lockRate(quoteID: quote.id)
    }

    private static func checkNameIfReady(_ state: inout SendState) -> SendEffect? {
        guard state.draft.reference.count >= referenceMinDigits else { return nil }
        state.draft.nameCheck = .checking
        return .checkName(state.draft.rail, reference: state.draft.reference)
    }
}
