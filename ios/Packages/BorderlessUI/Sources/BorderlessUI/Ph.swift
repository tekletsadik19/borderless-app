import SwiftUI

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
        Image(icon.assetName(weight), bundle: .module)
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
        let source = UIImage(named: icon.assetName(weight), in: .module, with: nil) ?? UIImage()
        let rendered = UIGraphicsImageRenderer(size: CGSize(width: size, height: size)).image { _ in
            source.draw(in: CGRect(x: 0, y: 0, width: size, height: size))
        }
        self.init(uiImage: rendered.withRenderingMode(.alwaysTemplate))
    }

    /// The bare icon image, for APIs that need an `Image` (tab items, labels).
    init(ph icon: PhIcon, _ weight: PhWeight = .regular) {
        self.init(icon.assetName(weight), bundle: .module)
    }
}
