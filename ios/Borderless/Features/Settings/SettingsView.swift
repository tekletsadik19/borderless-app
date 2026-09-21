import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Settings, laid out from the launch feature list: profile (#5), security
/// (#3, #23), language (#4), help and safety (#19-#22), rewards (#32, #33).
/// What can be real today is real; the rest says "coming soon" honestly.
struct SettingsView: View {
    let model: AppModel
    var flags = FeatureFlags()

    @AppStorage("hideBalances") private var hideBalances = false
    @AppStorage("accountFrozen") private var frozen = false
    @AppStorage("pref.securityAlerts") private var securityAlerts = true
    @State private var sheet: SettingsSheet?
    @State private var confirmsFreeze = false
    @State private var confirmsSignOut = false

    enum SettingsSheet: Identifiable {
        case language, notifications, scamTips, device, reportProblem, invite, rewards, changePasscode, help
        case comingSoon(LocalizedStringKey)

        var id: String {
            switch self {
            case .language: "language"
            case .notifications: "notifications"
            case .scamTips: "scams"
            case .device: "device"
            case .reportProblem: "report"
            case .invite: "invite"
            case .rewards: "rewards"
            case .changePasscode: "changePasscode"
            case .help: "help"
            case .comingSoon: "soon"
            }
        }
    }

    private var session: StoredSession? { model.session }

    private var nameParts: [String] { [session?.firstName, session?.lastName].compactMap { $0 }.filter { !$0.isEmpty } }
    private var hasName: Bool { !nameParts.isEmpty }
    private var name: String { hasName ? nameParts.joined(separator: " ") : String(localized: "Your account") }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: BSpacing.lg) {
                Text("Settings").bFont(.largeTitle).foregroundStyle(BColor.textPrimary)
                    .accessibilityAddTraits(.isHeader)
                ProfileHeader(name: name, hasName: hasName, phone: session?.phone, verification: session?.verification ?? .notStarted) {
                    sheet = .comingSoon("Identity verification")
                }
                security
                preferences
                help
                if flags.referral { rewards }
                legal
                about
                signOut
            }
            .padding(.horizontal, BSpacing.lg)
            .padding(.bottom, BSpacing.xl)
        }
        .scrollIndicators(.hidden)
        .background(BColor.background)
        .sheet(item: $sheet) { sheet in
            switch sheet {
            case .language: SettingsLanguageSheet(model: model)
            case .notifications: NotificationsSheet()
            case .scamTips: ScamTipsView()
            case .device: DeviceSheet()
            case .reportProblem: ReportProblemView(transfers: model.send.transfers)
            case .invite: InviteFriendsView(model: RewardsViewModel())
            case .rewards: RewardsView(model: RewardsViewModel())
            case .changePasscode: ChangePasscodeSheet(identity: model.identityClient) { self.sheet = nil }
            case .help: HelpCenterView().presentationDetents([.large])
            case .comingSoon(let title): ComingSoonView(title: title).presentationDetents([.medium])
            }
        }
        .confirmationDialog("Freeze your account?", isPresented: $confirmsFreeze, titleVisibility: .visible) {
            Button("Freeze account", role: .destructive) { frozen = true }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("Sending and adding money pause until you unfreeze. Your balance stays safe.")
        }
        .confirmationDialog("Sign out of Borderless?", isPresented: $confirmsSignOut, titleVisibility: .visible) {
            Button("Sign out", role: .destructive) { model.signOut() }
            Button("Cancel", role: .cancel) {}
        }
    }

    // MARK: Security (#3, #23)

    private var security: some View {
        SettingsGroup(title: "Security") {
            SettingsToggleRow(
                icon: .scanSmiley, title: "Face ID", subtitle: "Unlock the app and confirm payments.",
                isOn: Binding(get: { session?.biometricsEnabled ?? false }, set: { on in Task { await model.setBiometrics(on) } })
            )
            SettingsRow(icon: .lock, title: "Change passcode") { sheet = .changePasscode }
            SettingsRow(icon: .shieldCheck, title: "Trusted devices", detail: String(localized: "This iPhone")) { sheet = .device }
            SettingsToggleRow(icon: .bellRinging, title: "Security alerts", subtitle: "Tell me about new sign-ins and devices.", isOn: $securityAlerts)
            SettingsToggleRow(
                icon: .warning, title: "Freeze account", subtitle: frozen ? "Sending and adding money are paused." : "Pause everything if you lose your phone.",
                tint: BColor.danger, isLast: true,
                isOn: Binding(get: { frozen }, set: { on in if on { confirmsFreeze = true } else { frozen = false } })
            )
        }
    }

    // MARK: Preferences (#4)

    private var preferences: some View {
        SettingsGroup(title: "Preferences") {
            SettingsRow(icon: .globe, title: "Language", detail: model.language.option.nativeName) { sheet = .language }
            AppearanceRow()
            SettingsRow(icon: .bellRinging, title: "Notifications") { sheet = .notifications }
            SettingsToggleRow(icon: .eye, title: "Hide balances", subtitle: "Show •••• instead of amounts on Home.", isLast: true, isOn: $hideBalances)
        }
    }

    // MARK: Help and safety (#19-#22)

    private var help: some View {
        SettingsGroup(title: "Help and safety") {
            SettingsRow(icon: .users, title: "Chat with support") { sheet = .comingSoon("Chat with support") }
            SettingsRow(icon: .fileText, title: "Help center") { sheet = .help }
            SettingsRow(icon: .warningCircle, title: "Report a problem") { sheet = .reportProblem }
            SettingsRow(icon: .shieldCheck, title: "Avoid scams", isLast: true) { sheet = .scamTips }
        }
    }

    // MARK: Rewards (#32, #33)

    private var rewards: some View {
        SettingsGroup(title: "Rewards") {
            SettingsRow(icon: .users, title: "Invite friends") { sheet = .invite }
            SettingsRow(icon: .star, title: "Rewards", isLast: true) { sheet = .rewards }
        }
    }

    // MARK: Legal and data

    private var legal: some View {
        SettingsGroup(title: "Legal and data") {
            SettingsRow(icon: .fileText, title: "Terms of service") { sheet = .comingSoon("Terms of service") }
            SettingsRow(icon: .lock, title: "Privacy policy") { sheet = .comingSoon("Privacy policy") }
            SettingsRow(icon: .identificationCard, title: "Your data", isLast: true) { sheet = .comingSoon("Your data") }
        }
    }

    // MARK: About

    private var about: some View {
        SettingsGroup(title: "About") {
            HStack(spacing: BSpacing.sm) {
                Text("Version").bFont(.body).foregroundStyle(BColor.textPrimary)
                Spacer()
                Text(verbatim: "\(BuildInfo.version) (\(BuildInfo.build))").bFont(.callout).monospacedDigit().foregroundStyle(BColor.textSecondary)
            }
            .padding(.horizontal, BSpacing.sm)
            .frame(minHeight: 52)
            .accessibilityElement(children: .combine)
            if BuildInfo.isSimulated {
                Rectangle().fill(BColor.separator).frame(height: 1).padding(.leading, BSpacing.sm)
                HStack(alignment: .top, spacing: BSpacing.sm) {
                    Text("Simulated").bFont(.caption).fontWeight(.semibold).foregroundStyle(BColor.textPrimary)
                        .padding(.horizontal, BSpacing.xs).padding(.vertical, 3)
                        .background(BColor.gold.opacity(0.3), in: Capsule())
                    Text("This is a demo build. No real money moves and no real documents are collected.")
                        .bFont(.caption).foregroundStyle(BColor.textSecondary).fixedSize(horizontal: false, vertical: true)
                }
                .padding(BSpacing.sm)
                .accessibilityElement(children: .combine)
            }
        }
    }

    private var signOut: some View {
        Button { confirmsSignOut = true } label: {
            Text("Sign out")
                .bFont(.headline)
                .foregroundStyle(BColor.danger)
                .frame(maxWidth: .infinity, minHeight: BSize.button)
                .background(BColor.surface, in: Capsule())
        }
        .buttonStyle(.plain)
    }
}

// MARK: Sheets

private struct SheetFrame<Content: View>: View {
    let title: LocalizedStringKey
    @ViewBuilder let content: Content
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: BSpacing.md) {
                HStack {
                    Text(title).bFont(.largeTitle).foregroundStyle(BColor.textPrimary).accessibilityAddTraits(.isHeader)
                    Spacer()
                    Button { dismiss() } label: {
                        Ph(.x, .bold, size: 18).foregroundStyle(BColor.textPrimary)
                            .frame(width: BSize.avatar, height: BSize.avatar)
                            .background(BColor.surface, in: Circle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(Text("Close"))
                }
                content
            }
            .padding(BSpacing.lg)
        }
        .scrollIndicators(.hidden)
        .background(BColor.background)
    }
}

private struct SettingsLanguageSheet: View {
    let model: AppModel
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        SheetFrame(title: "Language") {
            LanguagePickerView(options: AppLanguage.allCases.map(\.option), selection: model.language.option.id) { option in
                if let language = AppLanguage.allCases.first(where: { $0.option.id == option.id }) {
                    model.changeLanguage(language)
                    dismiss()
                }
            }
        }
    }
}

private struct NotificationsSheet: View {
    @AppStorage("pref.transferUpdates") private var transfers = true
    @AppStorage("pref.rateAlerts") private var rates = true
    @AppStorage("pref.offers") private var offers = false

    var body: some View {
        SheetFrame(title: "Notifications") {
            SettingsGroup(title: "Tell me about") {
                SettingsToggleRow(icon: .paperPlaneTilt, title: "Transfer updates", subtitle: "When money is sent, delayed or delivered.", isOn: $transfers)
                SettingsToggleRow(icon: .bellRinging, title: "Rate alerts", subtitle: "When the rate reaches a level you set.", isOn: $rates)
                SettingsToggleRow(icon: .star, title: "Offers and holidays", subtitle: "Genna, Fasika, Meskel and rewards.", isLast: true, isOn: $offers)
            }
            Text("Security alerts are set under Security. We only ever use notifications to help you, never to pressure you.")
                .bFont(.caption).foregroundStyle(BColor.textSecondary)
        }
    }
}

/// Feature #22: the warnings that matter for this corridor.
struct ScamTipsView: View {
    private let tips: [(icon: PhIcon, title: LocalizedStringKey, body: LocalizedStringKey)] = [
        (.lock, "We never ask for your passcode or a code", "Borderless will never message, call or email you for your passcode or a one-time code. Anyone who does is not us."),
        (.users, "Only send to people you know", "If someone you haven't met asks for money, or a deal sounds too good, stop and ask family first."),
        (.check, "Check the name before you pay", "We show the name on the account. If it isn't who you expect, don't send."),
        (.warningCircle, "Use licensed channels", "Informal transfers can get a family's account restricted. Licensed apps keep a receipt and a way to get help."),
        (.clock, "Urgent means suspicious", "Pressure to act right now is a warning sign. A real transfer can wait while you check."),
    ]

    var body: some View {
        SheetFrame(title: "Avoid scams") {
            Text("Five things to check before you send money.").bFont(.body).foregroundStyle(BColor.textSecondary)
            SettingsGroup(title: "Stay safe") {
                ForEach(Array(tips.enumerated()), id: \.offset) { index, tip in
                    HStack(alignment: .top, spacing: BSpacing.sm) {
                        Ph(tip.icon, .regular, size: 20).foregroundStyle(BColor.accent)
                            .frame(width: 36, height: 36).background(BColor.background, in: Circle())
                        VStack(alignment: .leading, spacing: BSpacing.xxs) {
                            Text(tip.title).bFont(.headline).foregroundStyle(BColor.textPrimary)
                            Text(tip.body).bFont(.callout).foregroundStyle(BColor.textSecondary).fixedSize(horizontal: false, vertical: true)
                        }
                    }
                    .padding(BSpacing.sm)
                    .accessibilityElement(children: .combine)
                    if index < tips.count - 1 { Rectangle().fill(BColor.separator).frame(height: 1).padding(.leading, 60) }
                }
            }
        }
    }
}

/// Feature #23, device binding: the account is tied to this phone, so a
/// stolen login on another device can't move money.
private struct DeviceSheet: View {
    var body: some View {
        SheetFrame(title: "Trusted devices") {
            HStack(spacing: BSpacing.sm) {
                Ph(.shieldCheck, .fill, size: 24).foregroundStyle(BColor.success)
                    .frame(width: 44, height: 44).background(BColor.background, in: Circle())
                VStack(alignment: .leading, spacing: BSpacing.xxs) {
                    Text("This iPhone").bFont(.headline).foregroundStyle(BColor.textPrimary)
                    Text(verbatim: "iOS \(UIDevice.current.systemVersion)").bFont(.callout).foregroundStyle(BColor.textSecondary)
                }
                Spacer()
                Text("Trusted").bFont(.caption).fontWeight(.semibold).foregroundStyle(BColor.success)
                    .padding(.horizontal, BSpacing.xs).padding(.vertical, 3)
                    .background(BColor.success.opacity(0.14), in: Capsule())
            }
            .cardStyle()
            Text("Your account is tied to this phone. Signing in on a new device needs a fresh code, and we'll alert you when it happens.")
                .bFont(.callout).foregroundStyle(BColor.textSecondary).fixedSize(horizontal: false, vertical: true)
        }
    }
}
