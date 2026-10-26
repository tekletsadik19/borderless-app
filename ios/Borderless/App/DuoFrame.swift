import SwiftUI

#if DEBUG
/// Design review stand-in for iPhone Duo: Xcode ships no Duo simulator, so
/// `-DEBUG_DUO inner|outer|innerLandscape|outerLandscape` lays the app out at
/// the Duo's logical size and scales it to fit whatever simulator is running.
/// Point sizes are derived (Apple's pixel counts / 3), not published by Apple:
/// inner 1878x2670 px, outer 1398x2034 px.
enum DuoFrame {
    static let inner = CGSize(width: 626, height: 890)
    static let outer = CGSize(width: 466, height: 678)

    static var size: CGSize? {
        let args = ProcessInfo.processInfo.arguments
        guard let i = args.firstIndex(of: "-DEBUG_DUO"), args.indices.contains(i + 1) else { return nil }
        let value = args[i + 1]
        let base = value.hasPrefix("outer") ? outer : inner
        return value.hasSuffix("Landscape") ? CGSize(width: base.height, height: base.width) : base
    }
}

struct DuoFrameModifier: ViewModifier {
    func body(content: Content) -> some View {
        if let size = DuoFrame.size {
            GeometryReader { proxy in
                let scale = min(1, proxy.size.width / size.width, proxy.size.height / size.height)
                content
                    .frame(width: size.width, height: size.height)
                    .clipShape(RoundedRectangle(cornerRadius: 24))
                    .scaleEffect(scale)
                    .frame(width: proxy.size.width, height: proxy.size.height)
            }
            .background(Color.black.ignoresSafeArea())
        } else {
            content
        }
    }
}
#endif

extension View {
    @ViewBuilder func duoFrameForReview() -> some View {
        #if DEBUG
        modifier(DuoFrameModifier())
        #else
        self
        #endif
    }
}
