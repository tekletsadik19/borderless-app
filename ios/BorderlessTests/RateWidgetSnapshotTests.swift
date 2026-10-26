import SwiftUI
import WidgetKit
import XCTest
@testable import Borderless

/// Draws the rate widget to PNGs (light and dark) so the design can be looked
/// at without a widget host. Set TEST_RUNNER_WIDGET_SNAPSHOT_DIR to keep them.
@MainActor
final class RateWidgetSnapshotTests: XCTestCase {
    private let entry = RateEntry(date: Date(timeIntervalSince1970: 1_800_000_000), rate: 165)

    private func render(_ family: WidgetFamily, size: CGSize, scheme: ColorScheme, name: String) throws {
        let view = RateWidgetContent(entry: entry, family: family)
            .padding(16)
            .frame(width: size.width, height: size.height)
            .background(RateWidgetBackground())
            .clipShape(RoundedRectangle(cornerRadius: 26))
            .environment(\.colorScheme, scheme)
        let renderer = ImageRenderer(content: view)
        renderer.scale = 3
        let image = try XCTUnwrap(renderer.uiImage)
        let data = try XCTUnwrap(image.pngData())
        let dir = ProcessInfo.processInfo.environment["WIDGET_SNAPSHOT_DIR"] ?? NSTemporaryDirectory()
        try data.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(name).png"))
    }

    func testRendersSmallAndMediumInLightAndDark() throws {
        for (scheme, label) in [(ColorScheme.light, "light"), (.dark, "dark")] {
            try render(.systemSmall, size: CGSize(width: 158, height: 158), scheme: scheme, name: "rate-small-\(label)")
            try render(.systemMedium, size: CGSize(width: 338, height: 158), scheme: scheme, name: "rate-medium-\(label)")
        }
    }
}
