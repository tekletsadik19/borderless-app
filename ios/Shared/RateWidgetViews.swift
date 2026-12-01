import BorderlessNetworking
import BorderlessUI
import SwiftUI
import WidgetKit

/// Where the widget gets its number. Today it is the same stand-in rate the
/// Send flow quotes with; when `quotes-fx` is live, this is the one place that
/// changes.
enum RateSource {
    static func current(for currency: Currency = .eur) -> Double { currency.etbRate }
}

struct RateEntry: TimelineEntry {
    let date: Date
    let rate: Double
}

/// The widget's look, drawn from the app's own pieces (Manrope, the vector
/// flags, the colour tokens) so it reads as part of Borderless. Lives in
/// Shared so a test can render it to an image.
struct RateWidgetContent: View {
    let entry: RateEntry
    let family: WidgetFamily

    private func format(_ value: Double, digits: Int) -> String {
        value.formatted(.number.precision(.fractionLength(digits)))
    }

    var body: some View {
        switch family {
        case .accessoryInline:
            Text("1 EUR = \(format(entry.rate, digits: 2)) ETB")
        case .accessoryCircular:
            VStack(spacing: 0) {
                Text(verbatim: "€1").font(.caption2.weight(.semibold))
                Text(verbatim: format(entry.rate, digits: 0)).font(.title3.bold().monospacedDigit()).minimumScaleFactor(0.6)
                Text(verbatim: "ETB").font(.system(size: 9, weight: .semibold))
            }
        case .accessoryRectangular:
            VStack(alignment: .leading, spacing: 1) {
                Text(verbatim: "EUR → ETB").font(.caption.weight(.semibold))
                Text(verbatim: format(entry.rate, digits: 2)).font(.title2.bold().monospacedDigit())
                Text("Updated \(entry.date, style: .time)").font(.caption2).foregroundStyle(.secondary)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        case .systemMedium:
            HStack(alignment: .center, spacing: BSpacing.md) {
                hero
                conversions
            }
        default:
            hero
        }
    }

    private var flags: some View {
        HStack(spacing: -8) {
            FlagIcon(regionCode: "EU", size: 26)
            FlagIcon(regionCode: "ET", size: 26)
        }
    }

    private var sendPill: some View {
        HStack(spacing: 4) {
            Ph(.paperPlaneTilt, .fill, size: 12)
            Text("Send money").bFont(.caption, weight: .semibold)
        }
        .foregroundStyle(BColor.onAccent)
        .padding(.horizontal, 10)
        .frame(height: 28)
        .background(BGradient.accent, in: Capsule())
    }

    private var hero: some View {
        VStack(alignment: .leading, spacing: 0) {
            flags
            Spacer(minLength: 6)
            Text(verbatim: "1 EUR").bFont(.caption).foregroundStyle(BColor.textSecondary)
            HStack(alignment: .firstTextBaseline, spacing: 3) {
                Text(verbatim: format(entry.rate, digits: 2))
                    .bFont(.display).monospacedDigit().foregroundStyle(BColor.textPrimary)
                    .minimumScaleFactor(0.5).lineLimit(1)
                Text(verbatim: "ETB").bFont(.caption, weight: .semibold).foregroundStyle(BColor.textSecondary)
            }
            Spacer(minLength: 8)
            sendPill
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .leading)
    }

    private var conversions: some View {
        VStack(spacing: 0) {
            ForEach(Array([50, 100, 200].enumerated()), id: \.offset) { index, euros in
                if index > 0 { Rectangle().fill(BColor.separator).frame(height: 1) }
                HStack(alignment: .firstTextBaseline) {
                    Text(verbatim: "€\(euros)").bFont(.callout).foregroundStyle(BColor.textSecondary)
                    Spacer(minLength: 6)
                    Text(verbatim: format(Double(euros) * entry.rate, digits: 0))
                        .bFont(.callout, weight: .bold).monospacedDigit().foregroundStyle(BColor.textPrimary)
                    Text(verbatim: "ETB").bFont(.caption).foregroundStyle(BColor.textSecondary)
                }
                .frame(maxHeight: .infinity)
            }
        }
        .padding(.horizontal, BSpacing.sm)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
    }
}

/// The quiet backdrop the welcome screen uses: the page colour with a soft
/// brand-blue glow from the top right.
struct RateWidgetBackground: View {
    var body: some View {
        ZStack(alignment: .topTrailing) {
            BColor.background
            RadialGradient(colors: [BColor.accentStart.opacity(0.22), .clear], center: .topTrailing, startRadius: 0, endRadius: 220)
        }
    }
}
