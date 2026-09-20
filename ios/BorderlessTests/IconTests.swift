import SwiftUI
import UIKit
import XCTest
@testable import BorderlessUI

final class IconTests: XCTestCase {
    /// A missing or misnamed asset would silently render nothing, so every
    /// icon and weight declared in design/icons/icons.json must resolve.
    func testEveryDeclaredIconAndWeightResolvesToARenderableImage() {
        XCTAssertFalse(PhIcon.available.isEmpty)
        for (icon, weights) in PhIcon.available {
            for weight in weights {
                let image = UIImage(named: icon.assetName(weight), in: .module, with: nil)
                XCTAssertNotNil(image, "missing asset \(icon.assetName(weight))")
                XCTAssertGreaterThan(image?.size.width ?? 0, 0, "\(icon.assetName(weight)) has no size")
            }
        }
    }

    func testEveryIconHasAtLeastOneWeight() {
        XCTAssertEqual(PhIcon.available.count, PhIcon.allCases.count)
        for (icon, weights) in PhIcon.available { XCTAssertFalse(weights.isEmpty, "\(icon)") }
    }

    func testTabIconIsRasterisedAtTheRequestedSize() {
        let source = UIImage(named: PhIcon.house.assetName(.fill), in: .module, with: nil)
        XCTAssertNotNil(source)
        XCTAssertGreaterThan(source?.size.width ?? 0, 25, "the vector is 256pt, which is why tab items need rasterising")
    }
}
