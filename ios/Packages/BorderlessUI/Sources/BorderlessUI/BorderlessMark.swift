import SwiftUI

/// The Borderless logo: the "B" tile from `assets/app-logo.png`, clipped to
/// the same continuous corner the home-screen icon gets.
public struct BorderlessMark: View {
    private let size: CGFloat

    public init(size: CGFloat = 40) {
        self.size = size
    }

    public var body: some View {
        Image("AppLogo", bundle: .module)
            .resizable()
            .interpolation(.high)
            .scaledToFit()
            .frame(width: size, height: size)
            .clipShape(RoundedRectangle(cornerRadius: size * 0.225, style: .continuous))
            .accessibilityHidden(true)
    }
}
