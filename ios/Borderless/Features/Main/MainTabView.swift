import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// The signed-in app shell. A native TabView so the bar automatically
/// gets the current OS chrome (including the floating glass bar on iOS 26).
struct MainTabView: View {
    let model: AppModel
    @State private var selection = Tab.home
    @State private var showsSend = ProcessInfo.processInfo.arguments.contains("-DEBUG_OPEN_SEND")

    enum Tab: Hashable { case home, send, recipients, settings }

    /// Regular when idle, fill when selected: the same convention as the
    /// system tab bar, from one icon family that also ships on Android.
    private func tabLabel(_ title: LocalizedStringKey, _ icon: PhIcon, selected: Bool) -> some View {
        Label { Text(title) } icon: { Image(phTab: icon, selected ? .fill : .regular) }
    }

    var body: some View {
        TabView(selection: $selection) {
            HomeView(send: model.send, verification: model.session?.verification ?? .notStarted, onSend: { showsSend = true })
                .tabItem { tabLabel("Home", .house, selected: selection == .home) }
                .tag(Tab.home)
            Color.clear
                .tabItem { tabLabel("Send", .paperPlaneTilt, selected: selection == .send) }
                .tag(Tab.send)
            ComingSoonView(title: "Recipients")
                .tabItem { tabLabel("Recipients", .users, selected: selection == .recipients) }
                .tag(Tab.recipients)
            SettingsView(model: model)
                .tabItem { tabLabel("Settings", .gear, selected: selection == .settings) }
                .tag(Tab.settings)
        }
        .tint(BColor.accent)
        // Send is a task, not a place: it opens over the tabs like Revolut's
        // send sheet and returns to wherever the user was.
        .onChange(of: selection) { previous, current in
            guard current == .send else { return }
            selection = previous == .send ? .home : previous
            showsSend = true
        }
        .fullScreenCover(isPresented: $showsSend) {
            SendFlowView(model: model.send) { showsSend = false }
        }
    }
}

struct HomeView: View {
    let send: SendViewModel
    let verification: VerificationStatus
    let onSend: () -> Void
    @Environment(\.locale) private var locale

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: BSpacing.lg) {
                Text("Selam").bFont(.display).foregroundStyle(BColor.textPrimary)
                    .accessibilityAddTraits(.isHeader)
                Button(action: onSend) {
                    VStack(alignment: .leading, spacing: BSpacing.md) {
                        Text("Send money to Ethiopia").bFont(.largeTitle).foregroundStyle(BColor.onEmerald)
                            .multilineTextAlignment(.leading)
                            .fixedSize(horizontal: false, vertical: true)
                        RouteIllustration(dotted: BColor.onEmeraldMuted.opacity(0.7), plane: BColor.gold).frame(height: 72)
                        Text("Send money")
                            .bFont(.headline)
                            .foregroundStyle(BColor.emeraldEnd)
                            .padding(.horizontal, BSpacing.lg)
                            .frame(minHeight: 44)
                            .background(BColor.onEmerald, in: Capsule())
                    }
                    .padding(BSpacing.lg)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(BGradient.emerald, in: RoundedRectangle(cornerRadius: BRadius.lg))
                }
                .buttonStyle(.plain)

                if verification != .verified { verificationBanner }

                if let transfer = send.latestTransfer {
                    VStack(alignment: .leading, spacing: BSpacing.xs) {
                        Text("Latest transfer").bFont(.headline).foregroundStyle(BColor.textPrimary)
                        HStack {
                            VStack(alignment: .leading, spacing: BSpacing.xxs) {
                                Text(transfer.recipientName).bFont(.headline).foregroundStyle(BColor.textPrimary)
                                Text(status(transfer.status)).bFont(.callout).foregroundStyle(BColor.textSecondary)
                            }
                            Spacer()
                            Text(transfer.send.formatted(in: locale)).bFont(.headline).foregroundStyle(BColor.textPrimary).monospacedDigit()
                        }
                        .cardStyle()
                    }
                } else {
                    VStack(alignment: .leading, spacing: BSpacing.xs) {
                        Text("No transfers yet").bFont(.headline).foregroundStyle(BColor.textPrimary)
                        Text("Your transfers will appear here.").bFont(.callout).foregroundStyle(BColor.textSecondary)
                    }
                    .padding(.top, BSpacing.sm)
                }
            }
            .padding(BSpacing.lg)
        }
        .background(BColor.background)
    }

    private var verificationBanner: some View {
        HStack(alignment: .top, spacing: BSpacing.sm) {
            Ph(verification == .pending ? .clock : .identificationCard, verification == .pending ? .fill : .regular, size: 24)
                .foregroundStyle(BColor.ink)
                .frame(width: 32)
            VStack(alignment: .leading, spacing: BSpacing.xxs) {
                Text(verification == .pending ? "We're reviewing your documents" : "Verification needed")
                    .bFont(.headline).foregroundStyle(BColor.textPrimary)
                Text(verification == .pending
                     ? "This usually takes up to a day. We'll notify you as soon as it's done."
                     : "You'll need to verify your identity before your first transfer.")
                    .bFont(.callout).foregroundStyle(BColor.textSecondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Spacer(minLength: 0)
        }
        .cardStyle()
        .accessibilityElement(children: .combine)
    }

    private func status(_ status: TransferStatus) -> LocalizedStringKey {
        switch status {
        case .completed: "Delivered"
        case .failed, .refunded, .cancelled: "Couldn't complete"
        default: "On its way"
        }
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
