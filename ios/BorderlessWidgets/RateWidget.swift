import BorderlessUI
import SwiftUI
import WidgetKit

struct RateProvider: TimelineProvider {
    func placeholder(in context: Context) -> RateEntry { RateEntry(date: .now, rate: RateSource.current()) }

    func getSnapshot(in context: Context, completion: @escaping (RateEntry) -> Void) {
        completion(placeholder(in: context))
    }

    func getTimeline(in context: Context, completion: @escaping (Timeline<RateEntry>) -> Void) {
        let now = Date.now
        completion(Timeline(entries: [RateEntry(date: now, rate: RateSource.current())], policy: .after(now.addingTimeInterval(30 * 60))))
    }
}

/// Today's EUR to ETB rate, on the Home Screen and the Lock Screen. Tapping it
/// opens Send.
struct RateWidget: Widget {
    static let kind = "app.borderless.rate"

    var body: some WidgetConfiguration {
        StaticConfiguration(kind: Self.kind, provider: RateProvider()) { entry in
            RateWidgetRoot(entry: entry)
                .widgetURL(URL(string: "borderless://send"))
                .containerBackground(for: .widget) { RateWidgetBackground() }
        }
        .configurationDisplayName("Exchange rate")
        .description("Today's euro to birr rate, and what a few common amounts become.")
        .supportedFamilies([.systemMedium, .accessoryCircular, .accessoryRectangular, .accessoryInline])
    }
}

private struct RateWidgetRoot: View {
    let entry: RateEntry
    @Environment(\.widgetFamily) private var family

    var body: some View { RateWidgetContent(entry: entry, family: family) }
}

#Preview("Medium", as: .systemMedium) {
    RateWidget()
} timeline: {
    RateEntry(date: .now, rate: 165)
}
