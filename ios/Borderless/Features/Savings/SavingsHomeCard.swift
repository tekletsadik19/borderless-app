import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Savings on Home. It answers the two questions a home card should: how much,
/// and what do I do next. It appears in one of two places, never both:
///
/// - **`.top` (money in Savings):** an "earning now" card by the wallet: the
///   balance, the rate, what it earned this month, and an Add button that goes
///   straight to the add page. Tapping the rest opens Savings. Kept lean on
///   purpose; the chart lives on the Savings page.
/// - **`.bottom` (nothing saved yet):** a single quiet line at the end of Home,
///   below Activity, so it never pushes the wallet or the things a sender came to
///   do down the screen. No numbers and no controls: tapping it opens Savings,
///   which does the explaining. It can be dismissed; Savings stays in the
///   services list.
///
/// Always at today's rate and never a promise. Amounts hide with the wallet's balances.
/// The overview is loaded once by Home and handed to both placements.
struct SavingsHomeCard: View {
    enum Placement { case top, bottom }

    let overview: SavingsOverview?
    let placement: Placement
    let hidden: Bool
    let onOpen: () -> Void
    let onAdd: (Int?) -> Void
    @Environment(\.dynamicTypeSize) private var typeSize
    @AppStorage("savings.promo.dismissed") private var dismissed = false
    @Environment(\.locale) private var locale

    private var funded: Bool { (overview?.balance.minorUnits ?? 0) > 0 }

    var body: some View {
        Group {
            switch placement {
            case .top:
                if funded, let overview { earning(overview) }
            case .bottom:
                // Not before Home has heard back: no flash of an invitation that
                // turns into a balance. A dismissed invitation is gone.
                if overview != nil, !funded, !dismissed { invitation }
            }
        }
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
            Button(action: onOpen) {
                HStack(alignment: .center, spacing: BSpacing.sm) {
                    HomeChip(icon: .piggyBank, tint: BColor.accent)
                    VStack(alignment: .leading, spacing: BSpacing.xxs) {
                        Text("Put idle money to work").bFont(.headline).foregroundStyle(BColor.textPrimary)
                        Text("Earn a variable rate while it waits. Take it back any time.").bFont(.callout)
                            .foregroundStyle(BColor.textSecondary).fixedSize(horizontal: false, vertical: true)
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.trailing, BSpacing.md) // room for the dismiss button
                }
                .padding(BSpacing.md)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .homeCard()
            .accessibilityIdentifier("savings-invitation")

            Button { withAnimation(.snappy) { dismissed = true } } label: {
                Ph(.x, .bold, size: 12).foregroundStyle(BColor.textSecondary)
                    .frame(width: 44, height: 44).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(Text("Dismiss"))
            .accessibilityIdentifier("savings-invitation-dismiss")
        }
    }
}
