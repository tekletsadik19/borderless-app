import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// The signed-in app shell. A native TabView so the bar automatically
/// gets the current OS chrome (including the floating glass bar on iOS 26).
struct MainTabView: View {
    let model: AppModel
    @State private var selection = Tab.home
    @State private var showsSend = false

    enum Tab: Hashable { case home, send, recipients, settings }

    var body: some View {
        TabView(selection: $selection) {
            HomeView(send: model.send, verification: model.session?.verification ?? .notStarted, onSend: { showsSend = true })
                .tabItem { Label("Home", systemImage: "house.fill") }
                .tag(Tab.home)
            Color.clear
                .tabItem { Label("Send", systemImage: "paperplane.fill") }
                .tag(Tab.send)
            ComingSoonView(title: "Recipients")
                .tabItem { Label("Recipients", systemImage: "person.2.fill") }
                .tag(Tab.recipients)
            SettingsView(model: model)
                .tabItem { Label("Settings", systemImage: "gearshape.fill") }
                .tag(Tab.settings)
        }
        .tint(BColor.ink)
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
                Text("Home").bFont(.largeTitle).foregroundStyle(BColor.textPrimary)
                Button(action: onSend) {
                    VStack(alignment: .leading, spacing: BSpacing.md) {
                        Image(systemName: "paperplane.fill")
                            .font(.system(size: 22, weight: .semibold))
                            .foregroundStyle(BColor.onInk)
                        Text("Send money to Ethiopia").bFont(.title).foregroundStyle(BColor.onInk)
                            .multilineTextAlignment(.leading)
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
            Image(systemName: verification == .pending ? "clock.fill" : "person.text.rectangle")
                .font(.system(size: 20, weight: .medium))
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
