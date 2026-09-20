import BorderlessUI
import SwiftUI

/// Three value-proposition pages, then the single call to action.
struct WelcomeStepView: View {
    let model: OnboardingViewModel
    @State private var page = 0

    private struct Page {
        let symbol: String
        let title: LocalizedStringKey
        let subtitle: LocalizedStringKey
    }

    private let pages = [
        Page(symbol: "paperplane.fill", title: "Send money home", subtitle: "Fast transfers from Europe to Ethiopia, in a few taps."),
        Page(symbol: "eye.fill", title: "See every fee upfront", subtitle: "No hidden markups. You see exactly what arrives before you pay."),
        Page(symbol: "location.fill", title: "Follow it live", subtitle: "Track every transfer in plain words, right up to the moment it arrives."),
    ]

    var body: some View {
        VStack(alignment: .leading, spacing: BSpacing.lg) {
            HStack(spacing: BSpacing.xs) {
                RoundedRectangle(cornerRadius: BRadius.sm)
                    .fill(BColor.ink)
                    .frame(width: 32, height: 32)
                    .overlay(Text("B").font(.system(size: 18, weight: .bold)).foregroundStyle(BColor.onInk))
                Text("Borderless").bFont(.headline).foregroundStyle(BColor.textPrimary)
            }
            .accessibilityElement(children: .combine)
            .padding(.top, BSpacing.xs)

            TabView(selection: $page) {
                ForEach(Array(pages.enumerated()), id: \.offset) { index, item in
                    VStack(alignment: .leading, spacing: BSpacing.lg) {
                        Spacer()
                        Circle()
                            .fill(BColor.surface)
                            .frame(width: 168, height: 168)
                            .overlay(Image(systemName: item.symbol).font(.system(size: 64, weight: .semibold)).foregroundStyle(BColor.ink))
                            .frame(maxWidth: .infinity)
                            .accessibilityHidden(true)
                        Spacer()
                        VStack(alignment: .leading, spacing: BSpacing.xs) {
                            Text(item.title).bFont(.largeTitle).foregroundStyle(BColor.textPrimary)
                            Text(item.subtitle).bFont(.body).foregroundStyle(BColor.textSecondary)
                        }
                        .fixedSize(horizontal: false, vertical: true)
                    }
                    .tag(index)
                }
            }
            .tabViewStyle(.page(indexDisplayMode: .never))

            PageDots(count: pages.count, current: page)
                .frame(maxWidth: .infinity)
            PrimaryButton("Get started") { model.send(.getStarted) }
        }
    }
}
