import BorderlessUI
import SwiftUI

struct SplashView: View {
    var body: some View {
        RoundedRectangle(cornerRadius: BRadius.lg)
            .fill(BColor.ink)
            .frame(width: 96, height: 96)
            .overlay(Text("B").font(.system(size: 54, weight: .bold)).foregroundStyle(BColor.onInk))
            .accessibilityLabel(Text("Borderless"))
    }
}
