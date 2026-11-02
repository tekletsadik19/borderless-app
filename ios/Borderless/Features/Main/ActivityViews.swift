import BorderlessNetworking
import BorderlessUI
import SwiftUI

// MARK: Status vocabulary

/// How a status reads and looks, in one place so Home, the history list and
/// the receipt never disagree.
enum TransferTone { case done, progress, failed }

extension TransferStatus {
    var tone: TransferTone {
        switch self {
        case .completed: .done
        case .failed, .refunded, .cancelled: .failed
        default: .progress
        }
    }

    var label: LocalizedStringKey {
        switch self {
        case .completed: "Delivered"
        case .refunded: "Refunded"
        case .failed: "Couldn't complete"
        case .cancelled: "Cancelled"
        case .complianceReview: "Under review"
        default: "On its way"
        }
    }
}

extension TransferTone {
    var foreground: Color {
        switch self {
        case .done: BColor.success
        case .progress: BColor.textPrimary
        case .failed: BColor.danger
        }
    }

    var background: Color {
        switch self {
        case .done: BColor.success.opacity(0.14)
        case .progress: BColor.gold.opacity(0.28)
        case .failed: BColor.danger.opacity(0.14)
        }
    }
}

struct StatusPill: View {
    let status: TransferStatus

    var body: some View {
        Text(status.label).bFont(.caption, weight: .semibold)
            .foregroundStyle(status.tone.foreground)
            .padding(.horizontal, BSpacing.xs).padding(.vertical, 3)
            .background(status.tone.background, in: Capsule())
    }
}

// MARK: Formatting

enum ActivityFormat {
    static func initials(_ name: String) -> String {
        name.split(separator: " ").prefix(2).compactMap(\.first).map(String.init).joined().uppercased()
    }

    /// "Today", "Yesterday", or "12 Sep" (with the year once it is not this one).
    static func day(_ date: Date, now: Date = .now, locale: Locale, calendar: Calendar = .current) -> String {
        if calendar.isDateInToday(date) { return String(localized: "Today", locale: locale) }
        if calendar.isDateInYesterday(date) { return String(localized: "Yesterday", locale: locale) }
        let sameYear = calendar.isDate(date, equalTo: now, toGranularity: .year)
        return sameYear
            ? date.formatted(.dateTime.day().month(.abbreviated).locale(locale))
            : date.formatted(.dateTime.day().month(.abbreviated).year().locale(locale))
    }

    static func month(_ date: Date, now: Date = .now, locale: Locale, calendar: Calendar = .current) -> String {
        if calendar.isDate(date, equalTo: now, toGranularity: .month) { return String(localized: "This month", locale: locale) }
        let sameYear = calendar.isDate(date, equalTo: now, toGranularity: .year)
        return sameYear
            ? date.formatted(.dateTime.month(.wide).locale(locale))
            : date.formatted(.dateTime.month(.wide).year().locale(locale))
    }

    /// Transfers grouped under a title, newest group first.
    static func grouped(_ transfers: [Transfer], now: Date = .now, locale: Locale, calendar: Calendar = .current) -> [(title: String, items: [Transfer])] {
        var groups: [(title: String, items: [Transfer])] = []
        for transfer in transfers {
            let title = month(transfer.createdAt, now: now, locale: locale, calendar: calendar)
            if let index = groups.firstIndex(where: { $0.title == title }) { groups[index].items.append(transfer) } else { groups.append((title, [transfer])) }
        }
        return groups
    }
}

extension Money {
    func compact(in locale: Locale) -> String {
        majorUnits.formatted(.currency(code: currency).locale(locale).precision(.fractionLength(0)))
    }
}

// MARK: Summary

/// What the sender sent home this month: the number people actually keep
/// track of, shown before the list (Revolut/Wise both lead with a summary).
struct ActivitySummary: View {
    let transfers: [Transfer]
    @Environment(\.locale) private var locale

    private var thisMonth: [Transfer] {
        transfers.filter { Calendar.current.isDate($0.createdAt, equalTo: .now, toGranularity: .month) && $0.status != .refunded && $0.status != .failed && $0.status != .cancelled }
    }

    var body: some View {
        let sent = thisMonth.reduce(Int64(0)) { $0 + $1.send.minorUnits }
        let received = thisMonth.reduce(Int64(0)) { $0 + $1.receive.minorUnits }
        HStack(spacing: 0) {
            stat("Sent this month", Money.eur(sent).compact(in: locale))
            Rectangle().fill(BColor.separator).frame(width: 1, height: 36)
            stat("Family received", Money.etb(received).compact(in: locale))
        }
        .padding(.vertical, BSpacing.sm)
        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
        .accessibilityElement(children: .combine)
    }

    private func stat(_ title: LocalizedStringKey, _ value: String) -> some View {
        VStack(spacing: BSpacing.xxs) {
            Text(value).bFont(.title).monospacedDigit().foregroundStyle(BColor.textPrimary)
                .minimumScaleFactor(0.6).lineLimit(1)
            Text(title).bFont(.caption).foregroundStyle(BColor.textSecondary)
        }
        .frame(maxWidth: .infinity)
    }
}

// MARK: Row

struct TransferRow: View {
    let transfer: Transfer
    let onTap: () -> Void
    @Environment(\.locale) private var locale

    var body: some View {
        Button(action: onTap) {
            HStack(spacing: BSpacing.sm) {
                Text(ActivityFormat.initials(transfer.recipientName))
                    .bFont(.headline).foregroundStyle(transfer.status.tone == .failed ? BColor.danger : BColor.accent)
                    .frame(width: 44, height: 44)
                    .background(BColor.surface, in: Circle())
                    .accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 3) {
                    Text(transfer.recipientName).bFont(.headline).foregroundStyle(BColor.textPrimary).lineLimit(1)
                    HStack(spacing: BSpacing.xs) {
                        // Plain coloured words, not a pill: the list stays quiet.
                        Text(transfer.status.label).bFont(.caption, weight: .semibold).foregroundStyle(transfer.status.tone.foreground)
                        Text(verbatim: "·").bFont(.caption).foregroundStyle(BColor.textSecondary)
                        Text(ActivityFormat.day(transfer.createdAt, locale: locale)).bFont(.caption).foregroundStyle(BColor.textSecondary)
                    }
                }
                Spacer(minLength: BSpacing.xs)
                VStack(alignment: .trailing, spacing: 3) {
                    Text(transfer.receive.compact(in: locale)).bFont(.headline).monospacedDigit()
                        .foregroundStyle(transfer.status.tone == .failed ? BColor.textSecondary : BColor.textPrimary)
                        .strikethrough(transfer.status.tone == .failed)
                    Text(transfer.send.compact(in: locale)).bFont(.caption).monospacedDigit().foregroundStyle(BColor.textSecondary)
                }
            }
            .frame(minHeight: BSize.row)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityHint(Text("Shows the receipt"))
    }
}

// MARK: Wallet row

/// A top-up, conversion or refund: money moving in the wallet, not a transfer.
struct WalletEntryRow: View {
    let entry: WalletEntry
    @Environment(\.locale) private var locale

    var body: some View {
        HStack(spacing: BSpacing.sm) {
            Ph(icon, .regular, size: 20).foregroundStyle(BColor.accent)
                .frame(width: 44, height: 44).background(BColor.surface, in: Circle())
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 3) {
                Text(title).bFont(.headline).foregroundStyle(BColor.textPrimary).lineLimit(2)
                Text(ActivityFormat.day(entry.date, locale: locale)).bFont(.caption).foregroundStyle(BColor.textSecondary)
            }
            Spacer(minLength: BSpacing.xs)
            Text(verbatim: amount).bFont(.headline).monospacedDigit()
                .foregroundStyle(inbound ? BColor.success : BColor.textPrimary)
        }
        .frame(minHeight: BSize.row)
        .accessibilityElement(children: .combine)
    }

    private var inbound: Bool {
        if case .conversion = entry.kind { return false }
        if case .savings(.deposited) = entry.kind { return false }
        return true
    }

    private var amount: String {
        switch entry.kind {
        case .conversion(let to): "\(to.formatted(in: locale))"
        case .savings(.deposited): "-" + entry.money.formatted(in: locale)
        default: "+" + entry.money.formatted(in: locale)
        }
    }

    private var icon: PhIcon {
        switch entry.kind {
        case .topUp(let method): method == .bank ? .shieldCheck : .creditCard
        case .conversion: .globe
        case .refund: .arrowUUpLeft
        case .savings: .piggyBank
        }
    }

    private var title: LocalizedStringKey {
        switch entry.kind {
        case .topUp(.bank): "Added by bank transfer"
        case .topUp(.card): "Added by card"
        case .conversion: "Converted \(entry.money.formatted(in: locale))"
        case .refund: "Refund to your balance"
        case .savings(.deposited): "Moved to Savings"
        case .savings(.withdrawn): "Withdrawn from Savings"
        }
    }
}

// MARK: Full history

struct ActivityView: View {
    let transfers: [Transfer]
    var walletEntries: [WalletEntry] = []
    let onOpen: (Transfer) -> Void
    @Environment(\.locale) private var locale
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: BSpacing.lg) {
                HStack {
                    ScreenHeading("Activity")
                    Button { dismiss() } label: {
                        Ph(.x, .bold, size: 18).foregroundStyle(BColor.textPrimary)
                            .frame(width: BSize.avatar, height: BSize.avatar)
                            .background(BColor.surface, in: Circle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(Text("Close"))
                }
                ActivitySummary(transfers: transfers)
                if !walletEntries.isEmpty {
                    VStack(alignment: .leading, spacing: BSpacing.xxs) {
                        Text("Wallet").bFont(.callout, weight: .semibold).foregroundStyle(BColor.textSecondary)
                        ForEach(walletEntries) { WalletEntryRow(entry: $0) }
                    }
                }
                ForEach(ActivityFormat.grouped(transfers, locale: locale), id: \.title) { group in
                    VStack(alignment: .leading, spacing: BSpacing.xxs) {
                        Text(group.title).bFont(.callout, weight: .semibold).foregroundStyle(BColor.textSecondary)
                        ForEach(group.items) { transfer in
                            TransferRow(transfer: transfer) { onOpen(transfer) }
                        }
                    }
                }
            }
            .padding(BSpacing.lg)
        }
        .scrollIndicators(.hidden)
        .background(BColor.background)
    }
}

// MARK: Receipt

/// The receipt for one transfer (#17): what left, what arrived, when, and
/// the two things a sender wants next: send it again, or get help.
struct TransferDetailView: View {
    let transfer: Transfer
    let onSendAgain: () -> Void
    let onHelp: () -> Void
    var onTalk: () -> Void = {}
    var onRepeat: (() -> Void)?
    /// Answers a request for information while the transfer is being checked.
    var onAnswer: (ReviewResponse) async -> Bool = { _ in false }
    @Environment(\.locale) private var locale
    @Environment(\.dismiss) private var dismiss
    @State private var answering = false

    /// A plain-text receipt, for Messages or Mail.
    private var shareText: String {
        "Borderless receipt: \(transfer.send.formatted(in: locale)) sent, \(transfer.receive.formatted(in: locale)) to \(transfer.recipientName). Reference \(String(transfer.id.prefix(8)).uppercased())."
    }

    var body: some View {
        VStack(spacing: BSpacing.lg) {
            HStack {
                ShareLink(item: shareText) {
                    Ph(.paperPlaneTilt, .bold, size: 18).foregroundStyle(BColor.textPrimary)
                        .frame(width: BSize.avatar, height: BSize.avatar)
                        .background(BColor.surface, in: Circle())
                }
                .accessibilityLabel(Text("Share receipt"))
                Spacer()
                Button { dismiss() } label: {
                    Ph(.x, .bold, size: 18).foregroundStyle(BColor.textPrimary)
                        .frame(width: BSize.avatar, height: BSize.avatar)
                        .background(BColor.surface, in: Circle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(Text("Close"))
            }
            VStack(spacing: BSpacing.xs) {
                Text(ActivityFormat.initials(transfer.recipientName))
                    .bFont(.title).foregroundStyle(BColor.accent)
                    .frame(width: 72, height: 72).background(BColor.surface, in: Circle())
                    .accessibilityHidden(true)
                Text(transfer.recipientName).bFont(.headline).foregroundStyle(BColor.textSecondary)
                Text(transfer.receive.formatted(in: locale)).bFont(.display).monospacedDigit()
                    .foregroundStyle(BColor.textPrimary).minimumScaleFactor(0.6).lineLimit(1)
                StatusPill(status: transfer.status)
            }
            if transfer.status == .complianceReview, let review = transfer.review {
                ReviewStatusCard(review: review, onAnswer: { answering = true }, onTalk: onTalk)
            }
            if let pickupCode = transfer.pickupCode { PickupCodeCard(code: pickupCode, isReady: transfer.status == .completed) }
            VStack(spacing: 0) {
                line("You sent", transfer.send.formatted(in: locale))
                line("They received", transfer.receive.formatted(in: locale))
                if let purpose = transfer.purpose { line("Purpose", String(localized: purposeTitle(purpose), locale: locale)) }
                if let method = transfer.payIn { line("Paid with", String(localized: methodTitle(method), locale: locale)) }
                line("Date", transfer.createdAt.formatted(.dateTime.day().month(.wide).year().hour().minute().locale(locale)))
                line("Reference", String(transfer.id.prefix(8)).uppercased(), last: true)
            }
            .padding(.horizontal, BSpacing.md)
            .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            if transfer.status == .refunded {
                Text("The payout didn't go through, so your money was returned in full.")
                    .bFont(.callout).foregroundStyle(BColor.textSecondary).multilineTextAlignment(.center)
            }
            Spacer(minLength: 0)
            VStack(spacing: BSpacing.xs) {
                PrimaryButton("Send again", icon: .paperPlaneTilt, action: onSendAgain)
                if let onRepeat, transfer.status == .completed {
                    PrimaryButton("Repeat this transfer", style: .outline, icon: .clock, action: onRepeat)
                }
                PrimaryButton("Talk to a person", style: .outline, action: onTalk)
                Button(action: onHelp) {
                    Text("Report a problem").bFont(.callout).foregroundStyle(BColor.textSecondary).frame(minHeight: 44)
                }
                .buttonStyle(.plain)
            }
        }
        .padding(BSpacing.lg)
        .background(BColor.background)
        .sheet(isPresented: $answering) { SourceOfFundsSheet(onSubmit: onAnswer) }
    }

    private func purposeTitle(_ purpose: TransferPurpose) -> String.LocalizationValue {
        switch purpose {
        case .family: "Family support"
        case .education: "School fees"
        case .medical: "Medical"
        case .housing: "Housing"
        case .gift: "A gift"
        case .savings: "Savings"
        case .business: "Business"
        case .other: "Something else"
        }
    }

    private func methodTitle(_ method: PayInMethod) -> String.LocalizationValue {
        switch method {
        case .wallet: "Your balance"
        case .bank: "Bank transfer"
        case .card: "Card"
        }
    }

    private func line(_ title: LocalizedStringKey, _ value: String, last: Bool = false) -> some View {
        VStack(spacing: 0) {
            HStack {
                Text(title).bFont(.callout).foregroundStyle(BColor.textSecondary)
                Spacer(minLength: BSpacing.sm)
                Text(value).bFont(.callout).monospacedDigit().foregroundStyle(BColor.textPrimary).multilineTextAlignment(.trailing)
            }
            .frame(minHeight: 48)
            if !last { Rectangle().fill(BColor.separator).frame(height: 1) }
        }
        .accessibilityElement(children: .combine)
    }
}
