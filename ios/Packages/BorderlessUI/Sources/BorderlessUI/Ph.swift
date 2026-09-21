import SwiftUI

extension PhIcon {
    /// The asset for `weight`, or the closest vendored weight when that
    /// combination was never exported. A missing asset would render nothing,
    /// so a screen asking for `.eye, .fill` still shows the eye.
    func resolvedAssetName(_ weight: PhWeight) -> String {
        let weights = Self.available.first { $0.icon == self }?.weights ?? []
        return assetName(weights.contains(weight) ? weight : (weights.first ?? weight))
    }
}

/// A Phosphor icon, tinted by `foregroundStyle`, scaling with Dynamic Type.
/// Decorative by default: give the enclosing control an accessibility label.
///
///     Ph(.house, .fill, size: 24).foregroundStyle(BColor.ink)
public struct Ph: View {
    private let icon: PhIcon
    private let weight: PhWeight
    @ScaledMetric private var size: CGFloat

    public init(_ icon: PhIcon, _ weight: PhWeight = .regular, size: CGFloat = 24) {
        self.icon = icon
        self.weight = weight
        _size = ScaledMetric(wrappedValue: size)
    }

    public var body: some View {
        Image(icon.resolvedAssetName(weight), bundle: .module)
            .renderingMode(.template)
            .resizable()
            .interpolation(.high)
            .scaledToFit()
            .frame(width: size, height: size)
            .accessibilityHidden(true)
    }
}

public extension Image {
    /// A template image rasterised at `size` points, for tab items, which
    /// use an image's intrinsic size (a bare 256pt vector would be huge).
    init(phTab icon: PhIcon, _ weight: PhWeight = .regular, size: CGFloat = 25) {
        let source = UIImage(named: icon.resolvedAssetName(weight), in: .module, with: nil) ?? UIImage()
        let rendered = UIGraphicsImageRenderer(size: CGSize(width: size, height: size)).image { _ in
            source.draw(in: CGRect(x: 0, y: 0, width: size, height: size))
        }
        self.init(uiImage: rendered.withRenderingMode(.alwaysTemplate))
    }

    /// The bare icon image, for APIs that need an `Image` (tab items, labels).
    init(ph icon: PhIcon, _ weight: PhWeight = .regular) {
        self.init(icon.resolvedAssetName(weight), bundle: .module)
    }
}

#if DEBUG
public enum PhDiagnostics {
    /// Prints, for the running device, whether each icon resolves and renders.
    /// Launch with `-DEBUG_ICON_CHECK` and read the console.
    @MainActor public static func run() {
        print("ICONCHECK bundle:", Bundle.module.bundlePath)
        var missing = 0
        for (icon, weights) in PhIcon.available {
            for weight in weights {
                let name = icon.assetName(weight)
                let image = UIImage(named: name, in: .module, with: nil)
                let rendered = ImageRenderer(content: Ph(icon, weight, size: 24).foregroundStyle(.black)).uiImage
                var ink = 0
                if let cg = rendered?.cgImage, let data = cg.dataProvider?.data, let bytes = CFDataGetBytePtr(data) {
                    let count = CFDataGetLength(data)
                    var index = 3
                    while index < count { if bytes[index] > 0 { ink += 1 }; index += 4 }
                }
                if image == nil || ink == 0 { missing += 1; print("ICONCHECK BAD", name, "image:", image?.size as Any, "inkPixels:", ink) }
            }
        }
        print("ICONCHECK done, bad =", missing, "of", PhIcon.available.reduce(0) { $0 + $1.weights.count })
        print("ICONCHECK fonts:", UIFont.familyNames.filter { $0.contains("Bricolage") || $0.contains("Noto") })
    }
}
#endif
