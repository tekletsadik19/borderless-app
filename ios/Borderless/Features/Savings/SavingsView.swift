import BorderlessNetworking
import BorderlessUI
import Charts
import SwiftUI

/// Savings: a balance that earns a variable rate while it waits. The rate is
/// always shown as variable and dated, never as a promise.
struct SavingsView: View {
    @State var model: SavingsViewModel
    /// Open straight on the add page (from Home's Add button). A positive value is typed in already.
    var startAdding: Int?
    @State private var started = false
    @Environment(\.locale) private var locale
    @Environment(\.dismiss) private var dismiss
    @Environment(\.dynamicTypeSize) private var typeSize
    @State private var move: SavingsDirection?
    @State private var showsEveryDay = false

    var body: some View {
        ServicePage(title: "Savings", subtitle: "Earn while your money waits.", onBack: { dismiss() }) {
            if model.isLoading {
                ProgressView().frame(maxWidth: .infinity, minHeight: 200)
            } else if let overview = model.overview {
                balanceCard(overview)
                if let message = model.message { Text(verbatim: message).bFont(.callout).foregroundStyle(BColor.danger) }
                if model.isEmpty {
                    ServiceEmpty(icon: .piggyBank, title: "Put idle money to work", message: "Money you move here earns a variable rate while it waits. Move it back to your balance any time.")
                } else {
                    stats(overview)
                    if overview.recentCredits.count > 1 { dailyChart(overview) }
                    history(overview)
                }
                disclosure
            } else {
                ServiceEmpty(icon: .warningCircle, title: "We couldn't load your Savings.", message: "Check your connection and try again.")
                PrimaryButton("Try again", style: .outline) { Task { await model.load() } }
            }
        } footer: {
            if model.overview != nil {
                // Side by side normally; stacked at accessibility text sizes, where two
                // labels no longer fit on one line and the buttons would crush each other.
                let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(spacing: BSpacing.xs)) : AnyLayout(HStackLayout(spacing: BSpacing.xs))
                layout {
                    PrimaryButton("Add to Savings", icon: .plus) { model.clearMessage(); move = .deposited }
                        .accessibilityIdentifier("savings-open-add")
                    if (model.overview?.balance.minorUnits ?? 0) > 0 {
                        PrimaryButton("Withdraw", style: .outline, icon: .arrowUUpLeft) { model.clearMessage(); move = .withdrawn }
                            .accessibilityIdentifier("savings-open-withdraw")
                    }
                }
            }
        }
        .task {
            await model.load()
            if let start = startAdding, !started {
                started = true
                model.prefill(euros: start > 0 ? start : nil)
                move = .deposited
            }
        }
        .fullScreenCover(item: $move) { direction in
            SavingsAmountPage(direction: direction, model: model)
        }
    }

    // MARK: Pieces

    private func balanceCard(_ overview: SavingsOverview) -> some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Text("Savings balance").bFont(.callout, weight: .semibold).foregroundStyle(BColor.onHeroMuted)
            Text(verbatim: overview.balance.formatted(in: locale)).bFont(.display).monospacedDigit().foregroundStyle(BColor.onHero)
                .minimumScaleFactor(0.6).lineLimit(1)
            HStack(spacing: BSpacing.xs) {
                Ph(.trendUp, .bold, size: 14)
                if overview.rateAvailable {
                    Text("\(SavingsFormat.rate(overview, locale: locale)) a year").bFont(.callout, weight: .semibold)
                } else {
                    Text("The rate isn't available right now.").bFont(.callout)
                }
            }
            .foregroundStyle(BColor.onHero)
            if let asOf = overview.rateAsOf {
                Text("Variable rate, as of \(asOf.formatted(date: .abbreviated, time: .omitted))").bFont(.caption).foregroundStyle(BColor.onHeroMuted)
            }
        }
        .padding(BSpacing.lg)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(BGradient.hero, in: RoundedRectangle(cornerRadius: BRadius.lg))
        .accessibilityElement(children: .combine)
    }

    /// Two figures that answer "what is this doing for me": what it has earned, and
    /// what it would earn over a year at today's rate.
    private func stats(_ overview: SavingsOverview) -> some View {
        let layout = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(spacing: BSpacing.xs)) : AnyLayout(HStackLayout(spacing: BSpacing.xs))
        let yearly = SavingsFormat.yearlyEstimate(balance: overview.balance, annualBasisPoints: overview.annualBasisPoints)
        return layout {
            statTile("Earned this month", value: "+" + overview.earnedThisMonth.formatted(in: locale), tint: BColor.success)
            if overview.rateAvailable {
                statTile("About a year, at today's rate", value: "+" + yearly.formatted(in: locale), tint: BColor.accent)
            }
        }
        // Equal heights: the longer title wraps, and the shorter tile should match it.
        .fixedSize(horizontal: false, vertical: true)
    }

    private func statTile(_ title: LocalizedStringKey, value: String, tint: Color) -> some View {
        VStack(alignment: .leading, spacing: BSpacing.xxs) {
            Text(title).bFont(.caption).foregroundStyle(BColor.textSecondary).fixedSize(horizontal: false, vertical: true)
            Text(verbatim: value).bFont(.title).monospacedDigit().foregroundStyle(tint).minimumScaleFactor(0.7).lineLimit(1)
        }
        .padding(BSpacing.md)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
        .accessibilityElement(children: .combine)
    }

    /// One bar a day, oldest to newest, with the latest one in full colour.
    private func dailyChart(_ overview: SavingsOverview) -> some View {
        let days = overview.recentCredits.reversed().map { credit in
            (id: credit.id, date: credit.date ?? .now, euros: Double(credit.amount.minorUnits) / 100)
        }
        let latest = days.last?.id
        return VStack(alignment: .leading, spacing: BSpacing.xs) {
            Text("Daily earnings").bFont(.headline).foregroundStyle(BColor.textPrimary)
            Chart(days, id: \.id) { day in
                BarMark(x: .value("Day", day.date, unit: .day), y: .value("Earned", day.euros), width: .ratio(0.6))
                    .cornerRadius(4)
                    .foregroundStyle(BColor.accent.opacity(day.id == latest ? 1 : 0.35))
            }
            .chartYScale(domain: 0...((days.map(\.euros).max() ?? 0.01) * 1.25))
            .chartYAxis(.hidden)
            .chartXAxis {
                AxisMarks(values: .stride(by: .day)) { _ in
                    AxisValueLabel(format: .dateTime.day().locale(locale), centered: true).foregroundStyle(BColor.textSecondary)
                }
            }
            .frame(height: 120)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text("Daily earnings"))
            .accessibilityValue(Text(verbatim: days.map { Money.eur(Int64(($0.euros * 100).rounded())).formatted(in: locale) }.joined(separator: ", ")))
        }
        .padding(BSpacing.md)
        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
    }

    private func history(_ overview: SavingsOverview) -> some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Button { withAnimation(.snappy) { showsEveryDay.toggle() } } label: {
                HStack(spacing: BSpacing.xs) {
                    Text(showsEveryDay ? "Hide every day" : "Show every day").bFont(.callout, weight: .semibold)
                    Ph(showsEveryDay ? .caretDown : .caretRight, .bold, size: 12)
                }
                .foregroundStyle(BColor.accent)
                .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            if showsEveryDay {
                ServiceGroup {
                    ForEach(overview.recentCredits) { credit in
                        HStack {
                            Text(verbatim: credit.date.map { $0.formatted(.dateTime.day().month(.abbreviated).locale(locale)) } ?? credit.day)
                                .bFont(.callout).foregroundStyle(BColor.textSecondary)
                            Spacer()
                            Text(verbatim: "+" + credit.amount.formatted(in: locale)).bFont(.callout, weight: .semibold).monospacedDigit().foregroundStyle(BColor.success)
                        }
                        .padding(.horizontal, BSpacing.sm).frame(minHeight: 48)
                        .accessibilityElement(children: .combine)
                        if credit.id != overview.recentCredits.last?.id { ServiceDivider() }
                    }
                }
            }
        }
    }

    private var disclosure: some View {
        Label { Text("The rate is variable and can change. It isn't guaranteed. You can move your money back to your balance whenever you like.") } icon: { Ph(.warningCircle, .regular, size: 14) }
            .bFont(.caption).foregroundStyle(BColor.textSecondary)
    }
}

extension SavingsDirection: Identifiable {
    public var id: String { self == .deposited ? "in" : "out" }
}

// MARK: - Amount

/// The amount to move, in whole euro. One-tap amounts, a plain preview of what
/// it does, and a confirmation that says where the money is now.
private struct SavingsAmountPage: View {
    private struct Receipt: Equatable {
        let direction: SavingsDirection
        let moved: Money
        let balance: Money
    }

    let direction: SavingsDirection
    let model: SavingsViewModel
    @State private var text = ""
    @State private var busy = false
    @State private var receipt: Receipt?
    @Environment(\.locale) private var locale
    @Environment(\.dismiss) private var dismiss

    private var adding: Bool { direction == .deposited }
    private var euros: Int64 { Int64(text) ?? 0 }
    /// The most that can move, in whole euro.
    private var limit: Int64 { (adding ? model.walletBalance : model.savingsBalance).minorUnits / 100 }
    private var rateBasisPoints: Int? { model.overview.flatMap { $0.rateAvailable ? $0.annualBasisPoints : nil } }

    var body: some View {
        Group {
            if let receipt { done(receipt) } else { editing }
        }
        .onAppear {
            if adding, text.isEmpty, let euros = model.takePrefill() { text = String(euros) }
        }
    }

    // MARK: Editing

    private var editing: some View {
        ServicePage(
            title: adding ? "Add to Savings" : "Withdraw",
            subtitle: adding ? "Moves from your balance. You can take it back any time." : "Goes back to your balance.",
            backIcon: .x, onBack: { dismiss() }
        ) {
            VStack(alignment: .leading, spacing: BSpacing.xs) {
                ServiceAmountField(prefix: "€", prompt: "0", text: $text)
                Text(adding ? "In your balance: \(model.walletBalance.formatted(in: locale))" : "In Savings: \(model.savingsBalance.formatted(in: locale))")
                    .bFont(.caption).foregroundStyle(BColor.textSecondary)
            }
            chips
            preview
            if let message = model.message { Text(verbatim: message).bFont(.callout).foregroundStyle(BColor.danger) }
        } footer: {
            PrimaryButton(adding ? "Add" : "Withdraw", isLoading: busy) { Task { await submit() } }
                .accessibilityIdentifier("savings-confirm")
                .disabled(euros <= 0 || euros > limit || busy)
        }
    }

    private var chips: some View {
        let amounts = SavingsFormat.presets(limitEuros: limit)
        return HStack(spacing: BSpacing.xs) {
            ForEach(amounts, id: \.self) { amount in chip(String(amount), label: Text(verbatim: amount.formatted(.number.locale(locale))), selected: text == String(amount)) }
            if limit > 0 { chip(String(limit), label: Text("Max"), selected: text == String(limit) && !amounts.contains(Int(limit))) }
        }
    }

    private func chip(_ value: String, label: Text, selected: Bool) -> some View {
        Button { text = value } label: {
            label.bFont(.callout, weight: .semibold).monospacedDigit()
                .foregroundStyle(selected ? BColor.onInk : BColor.textPrimary)
                .lineLimit(1).minimumScaleFactor(0.8)
                .frame(maxWidth: .infinity, minHeight: 40)
                .background(selected ? BColor.ink : BColor.surface, in: Capsule())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }

    /// What this move does, in a line: what it would earn, or that it comes straight back.
    @ViewBuilder private var preview: some View {
        if euros > 0, euros <= limit {
            HStack(alignment: .top, spacing: BSpacing.sm) {
                Ph(adding ? .trendUp : .check, .bold, size: 16).foregroundStyle(BColor.accent)
                    .frame(width: 36, height: 36).background(BColor.accent.opacity(0.12), in: Circle())
                VStack(alignment: .leading, spacing: 2) {
                    if adding, let bps = rateBasisPoints {
                        let yearly = SavingsFormat.yearlyEstimate(balance: .eur(euros * 100), annualBasisPoints: bps)
                        Text("About \(yearly.formatted(in: locale)) a year").bFont(.headline).foregroundStyle(BColor.textPrimary)
                        Text("At today's rate. It can change.").bFont(.caption).foregroundStyle(BColor.textSecondary)
                    } else if adding {
                        Text("Earns a variable rate while it waits.").bFont(.headline).foregroundStyle(BColor.textPrimary)
                    } else {
                        Text("Back in your balance right away.").bFont(.headline).foregroundStyle(BColor.textPrimary)
                        Text("It stops earning from now.").bFont(.caption).foregroundStyle(BColor.textSecondary)
                    }
                }
                Spacer(minLength: 0)
            }
            .padding(BSpacing.md)
            .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            .accessibilityElement(children: .combine)
        }
    }

    private func submit() async {
        busy = true
        let moving = Money.eur(euros * 100)
        let ok = adding ? await model.moveIn(euros: euros) : await model.moveOut(euros: euros)
        busy = false
        if ok { receipt = Receipt(direction: direction, moved: moving, balance: model.savingsBalance) }
    }

    // MARK: Done

    private func done(_ receipt: Receipt) -> some View {
        let added = receipt.direction == .deposited
        return WalletSuccessView(
            headline: added
                ? String(localized: "\(receipt.moved.formatted(in: locale)) added to Savings")
                : String(localized: "\(receipt.moved.formatted(in: locale)) withdrawn"),
            detail: added
                ? String(localized: "Your Savings balance is now \(receipt.balance.formatted(in: locale)).")
                : String(localized: "It's back in your balance. Savings now holds \(receipt.balance.formatted(in: locale))."),
            rows: summaryRows(receipt),
            secondaryTitle: added ? "Add more" : "Withdraw more",
            onSecondary: { text = ""; self.receipt = nil },
            onDone: { dismiss() }
        )
    }

    private func summaryRows(_ receipt: Receipt) -> [(title: LocalizedStringKey, value: String)] {
        var rows: [(title: LocalizedStringKey, value: String)] = [("Savings balance", receipt.balance.formatted(in: locale))]
        if let overview = model.overview, overview.rateAvailable {
            rows.append(("Rate", String(localized: "\(SavingsFormat.rate(overview, locale: locale)) a year, variable")))
        }
        return rows
    }
}
