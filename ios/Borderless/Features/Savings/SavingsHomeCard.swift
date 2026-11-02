import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Savings on Home. It answers the two questions a home card should: how much,
/// and what do I do next.
///
/// - **Money in Savings:** an "earning now" card: the balance, the rate, what it
///   earned this month, and an Add button that goes straight to the add page.
///   Tapping the rest opens Savings. Kept lean on purpose; the chart lives on the
///   Savings page.
/// - **Nothing saved yet:** a "what would it earn?" card with one-tap amounts and
///   a plain yearly figure, and a button that opens the add page with that
///   amount typed in. It can be dismissed; Savings stays in the services list.
///
/// Always at today's rate and never a promise. Amounts hide with the wallet's balances.
struct SavingsHomeCard: View {
    let client: any SavingsClient
    /// The wallet's balances: Savings reloads when they change, since a move changes both.
    let balances: [Balance]
    let hidden: Bool
    let onOpen: () -> Void
    let onAdd: (Int?) -> Void
    @State private var overview: SavingsOverview?
    @State private var sample = 100
    @Environment(\.dynamicTypeSize) private var typeSize
    @AppStorage("savings.promo.dismissed") private var dismissed = false
    @Environment(\.locale) private var locale

    private var funded: Bool { (overview?.balance.minorUnits ?? 0) > 0 }
    /// A dismissed invitation is gone; a card with money in it never is.
    private var isShown: Bool { funded || !dismissed }
    private var rateBasisPoints: Int? { overview.flatMap { $0.rateAvailable ? $0.annualBasisPoints : nil } }

    var body: some View {
        Group {
            if isShown {
                if funded, let overview { earning(overview) } else { invitation }
            }
        }
        .task(id: balances) { overview = try? await client.overview() }
    }

    // MARK: Money in Savings

    private func earning(_ overview: SavingsOverview) -> some View {
        HStack(alignment: .center, spacing: BSpacing.sm) {
            Button(action: onOpen) {
                HStack(alignment: .center, spacing: BSpacing.sm) {
                    HomeChip(icon: .piggyBank, tint: BColor.accent)
                    VStack(alignment: .leading, spacing: BSpacing.xxs) {
                        // Title and rate side by side; stacked at accessibility text sizes.
                        let header = typeSize.isAccessibilitySize ? AnyLayout(VStackLayout(alignment: .leading, spacing: BSpacing.xxs)) : AnyLayout(HStackLayout(spacing: BSpacing.xs))
                        header { title; if overview.rateAvailable { ratePill(overview) } }
                        Text(verbatim: hidden ? "••••" : overview.balance.formatted(in: locale))
                            .bFont(.title).monospacedDigit().foregroundStyle(BColor.textPrimary)
                            .minimumScaleFactor(0.7).lineLimit(1)
                        if !hidden, overview.earnedThisMonth.minorUnits > 0 {
                            Text("\(overview.earnedThisMonth.formatted(in: locale)) this month")
                                .bFont(.caption).monospacedDigit().foregroundStyle(BColor.success)
                        }
                    }
                    Spacer(minLength: BSpacing.xs)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityElement(children: .combine)

            Button { onAdd(nil) } label: {
                Ph(.plus, .bold, size: 18).foregroundStyle(BColor.onAccent)
                    .frame(width: 44, height: 44).background(BGradient.accent, in: Circle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(Text("Add to Savings"))
            .accessibilityIdentifier("savings-home-add")
        }
        .padding(BSpacing.md)
        .homeCard()
    }

    private var title: some View {
        Text("Savings").bFont(.headline).foregroundStyle(BColor.textPrimary).layoutPriority(1)
    }

    private func ratePill(_ overview: SavingsOverview) -> some View {
        Text("\(SavingsFormat.rate(overview, locale: locale)) a year")
            .bFont(.caption, weight: .semibold).foregroundStyle(BColor.accent)
            .padding(.horizontal, BSpacing.xs).padding(.vertical, 3)
            .background(BColor.accent.opacity(0.12), in: Capsule())
    }

    // MARK: Nothing saved yet

    private var invitation: some View {
        ZStack(alignment: .topTrailing) {
            VStack(alignment: .leading, spacing: BSpacing.sm) {
                HStack(alignment: .center, spacing: BSpacing.sm) {
                    HomeChip(icon: .piggyBank, tint: BColor.accent)
                    VStack(alignment: .leading, spacing: BSpacing.xxs) {
                        Text("Put idle money to work").bFont(.headline).foregroundStyle(BColor.textPrimary)
                        if rateBasisPoints == nil {
                            Text("Earn a variable rate while it waits. Take it back any time.").bFont(.callout)
                                .foregroundStyle(BColor.textSecondary).fixedSize(horizontal: false, vertical: true)
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.trailing, BSpacing.md) // room for the dismiss button
                }
                if let bps = rateBasisPoints { calculator(bps) }
            }
            .padding(BSpacing.md)
            .homeCard()
            Button { withAnimation(.snappy) { dismissed = true } } label: {
                Ph(.x, .bold, size: 12).foregroundStyle(BColor.textSecondary)
                    .frame(width: 44, height: 44).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(Text("Dismiss"))
        }
    }

    /// Pick an amount, see what it would earn in a year at today's rate, start with it.
    private func calculator(_ bps: Int) -> some View {
        let yearly = SavingsFormat.yearlyEstimate(balance: .eur(Int64(sample) * 100), annualBasisPoints: bps)
        return VStack(alignment: .leading, spacing: BSpacing.sm) {
            HStack(spacing: BSpacing.xs) {
                ForEach(Currency.eur.presets.filter { $0 != 200 }, id: \.self) { amount in
                    let selected = sample == amount
                    Button { withAnimation(.snappy) { sample = amount } } label: {
                        Text(verbatim: amount.formatted(.number.locale(locale))).bFont(.callout, weight: .semibold).monospacedDigit()
                            .foregroundStyle(selected ? BColor.onInk : BColor.textPrimary)
                            .frame(maxWidth: .infinity, minHeight: 40)
                            .background(selected ? BColor.ink : BColor.background, in: Capsule())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(Text(verbatim: Money.eur(Int64(amount) * 100).formatted(in: locale)))
                    .accessibilityAddTraits(selected ? .isSelected : [])
                }
            }
            VStack(alignment: .leading, spacing: 2) {
                Text("\(Money.eur(Int64(sample) * 100).formatted(in: locale)) earns about \(yearly.formatted(in: locale)) a year")
                    .bFont(.headline).foregroundStyle(BColor.textPrimary).contentTransition(.numericText())
                Text("At today's rate. It can change.").bFont(.caption).foregroundStyle(BColor.textSecondary)
            }
            PrimaryButton("Start saving") { onAdd(sample) }
        }
    }
}
