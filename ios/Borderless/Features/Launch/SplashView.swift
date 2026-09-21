import BorderlessUI
import SwiftUI

/// Matches the native launch screen (same canvas), so launch is one
/// continuous surface with the mark appearing on it.
struct SplashView: View {
    var body: some View {
        ZStack {
            BColor.background.ignoresSafeArea()
            BorderlessMark(size: 84)
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text("Borderless"))
    }
}
