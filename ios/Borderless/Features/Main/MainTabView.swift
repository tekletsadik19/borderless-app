import BorderlessUI
import SwiftUI

/// The signed-in app shell. A native TabView so the bar automatically
/// gets the current OS chrome (including the floating glass bar on iOS 26).
struct MainTabView: View {
    let model: AppModel

    var body: some View {
        TabView {
            HomeView()
                .tabItem { Label("Home", systemImage: "house.fill") }
            ComingSoonView(title: "Send money")
                .tabItem { Label("Send", systemImage: "paperplane.fill") }
            ComingSoonView(title: "Recipients")
                .tabItem { Label("Recipients", systemImage: "person.2.fill") }
            SettingsView(model: model)
                .tabItem { Label("Settings", systemImage: "gearshape.fill") }
        }
        .tint(BColor.ink)
    }
}

struct HomeView: View {
    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: BSpacing.lg) {
                Text("Home").bFont(.largeTitle).foregroundStyle(BColor.textPrimary)
                VStack(alignment: .leading, spacing: BSpacing.md) {
                    Image(systemName: "paperplane.fill")
                        .font(.system(size: 22, weight: .semibold))
                        .foregroundStyle(BColor.onInk)
                    Text("Send money to Ethiopia").bFont(.title).foregroundStyle(BColor.onInk)
                        .fixedSize(horizontal: false, vertical: true)
                    Text("Send money")
                        .bFont(.headline)
                        .foregroundStyle(BColor.ink)
                        .padding(.horizontal, BSpacing.lg)
                        .frame(minHeight: 44)
                        .background(BColor.onInk, in: Capsule())
                }
                .padding(BSpacing.lg)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(BColor.ink, in: RoundedRectangle(cornerRadius: BRadius.lg))

                VStack(alignment: .leading, spacing: BSpacing.xs) {
                    Text("No transfers yet").bFont(.headline).foregroundStyle(BColor.textPrimary)
                    Text("Your transfers will appear here.").bFont(.callout).foregroundStyle(BColor.textSecondary)
                }
                .padding(.top, BSpacing.sm)
            }
            .padding(BSpacing.lg)
        }
        .background(BColor.background)
    }
}

struct ComingSoonView: View {
    let title: LocalizedStringKey

    var body: some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Text(title).bFont(.largeTitle).foregroundStyle(BColor.textPrimary)
            Text("Coming soon").bFont(.body).foregroundStyle(BColor.textSecondary)
            Spacer()
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(BSpacing.lg)
        .background(BColor.background)
    }
}
