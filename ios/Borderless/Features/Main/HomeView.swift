import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Everything Home can ask the shell to do. Anything that is not the Send
/// flow is a place that does not exist yet; the shell decides how to say so.
enum HomeAction: Equatable {
    case send(String?, to: Recipient? = nil, from: Currency = .eur)
    case addMoney(Currency)
    case convert(from: Currency)
    /// Start holding a currency the wallet doesn't have a balance in yet (#43).
    case addCurrency
    case addRecipient
    case verify
    case invite
    case notifications
    case service(HomeService)
    case help
    case allActivity
    case openTransfer(Transfer)
    /// Opens the Chat Pay thread with this person, e.g. to answer a money request (#38).
    case openThread(Recipient)
}

/// The Wave 2 "more ways to help" tiles. Each maps to launch features
/// #24-#31 and is gated by its own feature flag in the real build.
enum HomeService: String, CaseIterable, Identifiable {
    case bills, familyPot, recurring, rateAlerts, split, card
    var id: String { rawValue }

    var title: LocalizedStringKey {
        switch self {
        case .bills: "Pay a bill"
        case .familyPot: "Family pot"
        case .recurring: "Recurring"
        case .rateAlerts: "Rate alerts"
        case .split: "Split a send"
        case .card: "Card"
        }
    }

    var subtitle: LocalizedStringKey {
        switch self {
        case .bills: "School, medical, utilities"
        case .familyPot: "Chip in together"
        case .recurring: "Send on a schedule"
        case .rateAlerts: "Send at your rate"
        case .split: "Several people, one send"
        case .card: "Spend from your wallet"
        }
    }

    var icon: PhIcon {
        switch self {
        case .bills: .fileText
        case .familyPot: .users
        case .recurring: .clock
        case .rateAlerts: .bellRinging
        case .split: .arrowsSplit
        case .card: .creditCard
        }
    }
}

/// Home, in the order a sender's attention runs: what needs me now, how much
/// will they get, who do I send to, what else can I do, what happened.
struct HomeView: View {
    let send: SendViewModel
    let verification: VerificationStatus
    var flags: FeatureFlags = .allOn
    /// The one true freeze flag, owned by `AppModel` (see its doc comment).
    let frozen: Bool
    let onAction: (HomeAction) -> Void

    @State private var currency: Currency = .eur
    @AppStorage("hideBalances") private var hideBalances = false
    @State private var dismissedBanners: Set<String> = []
    @State private var pendingRequest: PendingMoneyRequest?
    @Environment(\.locale) private var locale

    private var balances: [Balance] { flags.wallet ? send.state.balances : [] }
    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: BSpacing.xl) {
                topBar
                priority
                wallet
                promo
                recipientsStrip
                servicesStrip
                activity
            }
            .padding(.horizontal, BSpacing.lg)
            .padding(.bottom, BSpacing.xl)
        }
        .scrollIndicators(.hidden)
        .refreshable {
            await send.loadHistoryIfNeeded(force: true)
            await send.loadBalances()
            await loadPendingRequest()
        }
        .background(BColor.background)
        .task {
            await send.loadRecipientsIfNeeded()
            await send.loadBalances()
            await send.loadHistoryIfNeeded()
            await loadPendingRequest()
        }
    }

    private func loadPendingRequest() async {
        pendingRequest = (try? await send.chatPayClient.pendingRequests())?.first
    }

    // MARK: Top bar

    private var topBar: some View {
        HStack {
            Ph(.user, .fill, size: 22)
                .foregroundStyle(BColor.onInk)
                .frame(width: BSize.avatar, height: BSize.avatar)
                .background(BColor.ink, in: Circle())
                .accessibilityHidden(true)
            Text("Selam").bFont(.title).foregroundStyle(BColor.textPrimary)
                .accessibilityAddTraits(.isHeader)
            Spacer()
            Button { onAction(.help) } label: {
                Ph(.chatCircleDots, .regular, size: 22)
                    .foregroundStyle(BColor.textPrimary)
                    .frame(width: BSize.avatar, height: BSize.avatar)
                    .background(BColor.surface, in: Circle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(Text("Talk to a person"))
            Button { onAction(.notifications) } label: {
                Ph(.bellRinging, .regular, size: 22)
                    .foregroundStyle(BColor.textPrimary)
                    .frame(width: BSize.avatar, height: BSize.avatar)
                    .background(BColor.surface, in: Circle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(Text("Notifications"))
        }
        .frame(minHeight: BSize.topBar)
        .padding(.top, BSpacing.xs)
    }

    // MARK: Priority

    /// One thing needs the sender's attention at a time. A frozen account
    /// outranks a request from us, which outranks a transfer in flight, which
    /// outranks a promotion. Everything else waits its turn.
    @ViewBuilder private var priority: some View {
        if frozen {
            frozenNotice
        } else if send.activeTransfer?.review?.needsSender == true {
            liveTransfer
        } else if let next = currentBanner, !next.isDismissible {
            // Verification blocks sending, so it outranks a family request.
            banner
        } else if let pendingRequest {
            moneyRequestNotice(pendingRequest)
        } else if send.activeTransfer != nil {
            liveTransfer
        }
    }

    /// #38: a family member asked for a specific amount. Tapping opens the
    /// thread, where approving still opens Send for an explicit confirm.
    private func moneyRequestNotice(_ pending: PendingMoneyRequest) -> some View {
        let recipient = send.state.recipients.first { $0.id == pending.recipientID }
        return Button {
            if let recipient { onAction(.openThread(recipient)) }
        } label: {
            HStack(alignment: .top, spacing: BSpacing.sm) {
                Ph(.arrowUUpLeft, .fill, size: 24).foregroundStyle(BColor.gold).frame(width: 32, height: 32)
                VStack(alignment: .leading, spacing: BSpacing.xxs) {
                    Text("\(pending.request.requesterName) asked for \(pending.request.amount.formatted(in: locale))")
                        .bFont(.headline).foregroundStyle(BColor.textPrimary)
                    Text(pending.request.purpose.title).bFont(.callout).foregroundStyle(BColor.textSecondary)
                }
                Spacer(minLength: 0)
                Ph(.caretRight, .bold, size: 14).foregroundStyle(BColor.textSecondary)
            }
            .cardStyle()
        }
        .buttonStyle(.plain)
        .disabled(recipient == nil)
        .accessibilityElement(children: .combine)
        .accessibilityHint(Text("Opens the conversation to answer"))
    }

    private var currentBanner: HomeBanner? {
        HomeBanner.next(verification: verification, campaign: HomeCampaign.upcoming(), dismissed: dismissedBanners, flags: flags)
    }

    /// A promotion never pushes the balance down: it waits below it, one line, dismissible.
    @ViewBuilder private var promo: some View {
        if let next = currentBanner, next.isDismissible, !frozen {
            HomeBannerView(banner: next, compact: true, onAction: onAction) {
                withAnimation(.snappy) { _ = dismissedBanners.insert(next.id) }
            }
            .transition(.opacity)
        }
    }

    // MARK: Frozen

    /// A frozen account can't move money. Say so first, and where to undo it.
    @ViewBuilder private var frozenNotice: some View {
        if frozen {
            HStack(alignment: .top, spacing: BSpacing.sm) {
                Ph(.warning, .fill, size: 24).foregroundStyle(BColor.danger).frame(width: 32, height: 32)
                VStack(alignment: .leading, spacing: BSpacing.xxs) {
                    Text("Your account is frozen").bFont(.headline).foregroundStyle(BColor.textPrimary)
                    Text("Sending and adding money are paused. You can unfreeze in Settings.")
                        .bFont(.callout).foregroundStyle(BColor.textSecondary).fixedSize(horizontal: false, vertical: true)
                }
                Spacer(minLength: 0)
            }
            .cardStyle()
            .overlay(RoundedRectangle(cornerRadius: BRadius.md).strokeBorder(BColor.danger.opacity(0.5), lineWidth: 1))
            .accessibilityElement(children: .combine)
        }
    }

    // MARK: Banner

    @ViewBuilder private var banner: some View {
        let next = HomeBanner.next(verification: verification, campaign: HomeCampaign.upcoming(), dismissed: dismissedBanners, flags: flags)
        if let next {
            HomeBannerView(banner: next, compact: false, onAction: onAction) {
                withAnimation(.snappy) { _ = dismissedBanners.insert(next.id) }
            }
            .transition(.opacity.combined(with: .move(edge: .top)))
        }
    }

    // MARK: Live transfer

    /// A transfer in flight outranks everything but the banner: it is the one
    /// thing a sender opens the app to check.
    @ViewBuilder private var liveTransfer: some View {
        if let transfer = send.activeTransfer {
            let step = progressStep(transfer.status)
            let needsSender = transfer.review?.needsSender == true
            let liveMessage: LocalizedStringKey = needsSender ? "We need one thing from you to continue. Tap to answer." : liveText(transfer.status)
            Button { onAction(.openTransfer(transfer)) } label: {
            VStack(alignment: .leading, spacing: BSpacing.sm) {
                HStack {
                    Text("On its way to \(transfer.recipientName)").bFont(.headline).foregroundStyle(BColor.onHero)
                    Spacer(minLength: BSpacing.xs)
                    Text(transfer.receive.formatted(in: locale, fractionDigits: 0))
                        .bFont(.headline).monospacedDigit().foregroundStyle(BColor.onHero)
                }
                HStack(spacing: BSpacing.xxs) {
                    ForEach(0..<4, id: \.self) { index in
                        Capsule().fill(index < step ? BColor.onHero : BColor.onHero.opacity(0.25)).frame(height: 4)
                    }
                }
                .accessibilityHidden(true)
                Text(liveMessage).bFont(.callout, weight: needsSender ? .semibold : .regular)
                    .foregroundStyle(needsSender ? BColor.onHero : BColor.onHeroMuted)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .padding(BSpacing.md)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(BGradient.hero, in: RoundedRectangle(cornerRadius: BRadius.lg))
            .overlay(RoundedRectangle(cornerRadius: BRadius.lg).strokeBorder(BColor.gold, lineWidth: needsSender ? 2 : 0))
            }
            .buttonStyle(.plain)
            .accessibilityHint(Text("Shows the transfer"))
            .accessibilityElement(children: .combine)
        }
    }

    private func progressStep(_ status: TransferStatus) -> Int {
        switch status {
        case .quoteReserved, .payInPending: 1
        case .complianceReview: 2
        case .payInSettled: 2
        case .payoutPending: 3
        default: 4
        }
    }

    /// Plain language for every state, and a human when it is a review.
    private func liveText(_ status: TransferStatus) -> LocalizedStringKey {
        switch status {
        case .quoteReserved, .payInPending: "Waiting for your payment to arrive."
        case .complianceReview: "A quick safety check is under way. We'll update you here, and you can talk to a person anytime."
        case .payInSettled: "Payment received. Sending it to their wallet."
        default: "Almost there. It should land in minutes."
        }
    }

    // MARK: Wallet

    @ViewBuilder private var wallet: some View {
        if !balances.isEmpty {
            WalletCard(balances: balances, selected: $currency, hidden: $hideBalances, onAction: onAction)
        } else if flags.wallet && !send.state.balancesLoaded {
            // The balance hasn't answered yet: say so, don't imply it's empty.
            walletSkeleton
        } else if flags.wallet {
            // Loaded and genuinely empty: sending stays the main action; the wallet is offered, not hidden.
            PrimaryButton("Send money", icon: .paperPlaneTilt) { onAction(.send(nil, from: currency)) }
                .disabled(frozen)
            Button { onAction(.addMoney(.eur)) } label: {
                HStack(spacing: BSpacing.sm) {
                    Ph(.plus, .bold, size: 20).foregroundStyle(BColor.onAccent)
                        .frame(width: 44, height: 44).background(BGradient.accent, in: Circle())
                    VStack(alignment: .leading, spacing: BSpacing.xxs) {
                        Text("Add money").bFont(.headline).foregroundStyle(BColor.textPrimary)
                        Text("Hold euros in your wallet and send in one tap.").bFont(.callout).foregroundStyle(BColor.textSecondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    Spacer(minLength: 0)
                    Ph(.caretRight, .bold, size: 14).foregroundStyle(BColor.textSecondary)
                }
                .cardStyle()
            }
            .buttonStyle(.plain)
        }
    }

    /// Same shape as the real balance card, so nothing jumps when it swaps in.
    private var walletSkeleton: some View {
        VStack(alignment: .leading, spacing: BSpacing.md) {
            VStack(alignment: .leading, spacing: BSpacing.xxs) {
                RoundedRectangle(cornerRadius: 4).fill(BColor.surface).frame(width: 96, height: 14)
                RoundedRectangle(cornerRadius: 8).fill(BColor.surface).frame(width: 160, height: 40)
            }
            RoundedRectangle(cornerRadius: BRadius.md).fill(BColor.surface).frame(height: 56)
        }
        .accessibilityHidden(true)
    }

    // MARK: Recipients

    @ViewBuilder private var recipientsStrip: some View {
        let recipients = send.state.recipients
        VStack(alignment: .leading, spacing: BSpacing.sm) {
            Text("Send again").bFont(.headline).foregroundStyle(BColor.textPrimary)
            ScrollView(.horizontal) {
                HStack(alignment: .top, spacing: BSpacing.md) {
                    Button { onAction(.addRecipient) } label: {
                        VStack(spacing: BSpacing.xs) {
                            Ph(.plus, .bold, size: 22).foregroundStyle(BColor.accent)
                                .frame(width: 56, height: 56)
                                .overlay(Circle().strokeBorder(BColor.accent, style: StrokeStyle(lineWidth: 1.5, dash: [4, 4])))
                            Text("Add").bFont(.caption).foregroundStyle(BColor.textPrimary)
                                .frame(width: 64)
                        }
                    }
                    .buttonStyle(.plain)
                    if !send.state.recipientsLoaded {
                        ForEach(0..<3, id: \.self) { _ in
                            Circle().fill(BColor.surface).frame(width: 56, height: 56)
                        }
                        .accessibilityHidden(true)
                    }
                    ForEach(recipients) { recipient in
                        Button { onAction(.send(nil, to: recipient, from: currency)) } label: {
                            VStack(spacing: BSpacing.xs) {
                                Text(initials(recipient.displayName))
                                    .bFont(.headline).foregroundStyle(BColor.accent)
                                    .frame(width: 56, height: 56)
                                    .background(BColor.surface, in: Circle())
                                Text(recipient.displayName).bFont(.caption)
                                    .foregroundStyle(BColor.textPrimary).lineLimit(1)
                                    .frame(width: 64)
                            }
                        }
                        .buttonStyle(.plain)
                        .accessibilityIdentifier("send-again-\(recipient.id)")
                        // Hold for a shortcut: repeat the last amount, or a common one,
                        // without opening the full flow.
                        .contextMenu { quickSendMenu(recipient) }
                    }
                }
            }
            .scrollIndicators(.hidden)
        }
    }

    private func initials(_ name: String) -> String {
        name.split(separator: " ").prefix(2).compactMap(\.first).map(String.init).joined().uppercased()
    }

    /// The amount last sent to this person, so "send again" can mean exactly that.
    private func lastAmount(_ recipient: Recipient) -> Int64? {
        send.transfers.first { $0.recipientName == recipient.displayName }?.send.minorUnits
    }

    @ViewBuilder private func quickSendMenu(_ recipient: Recipient) -> some View {
        if let lastMinor = lastAmount(recipient) {
            let money = currency.money(lastMinor)
            Button {
                onAction(.send(String(lastMinor / 100), to: recipient, from: currency))
            } label: {
                Label { Text("Send \(money.formatted(in: locale)) again") } icon: { Ph(.paperPlaneTilt, .bold, size: 16) }
            }
        }
        ForEach(currency.presets, id: \.self) { preset in
            Button {
                onAction(.send(String(preset), to: recipient, from: currency))
            } label: {
                Text(currency.money(Int64(preset) * 100).formatted(in: locale))
            }
        }
        Button { onAction(.openThread(recipient)) } label: {
            Label { Text("Message") } icon: { Ph(.chatCircleDots, .regular, size: 16) }
        }
    }

    // MARK: Services

    private var moreServices: [HomeService] { HomeService.allCases.filter(flags.services.contains) }

    /// Shown directly, not tucked behind another tap: rounded-square tiles,
    /// the same footprint as "Send again" so the two rows read as a pair.
    @ViewBuilder private var servicesStrip: some View {
        if !moreServices.isEmpty {
            VStack(alignment: .leading, spacing: BSpacing.sm) {
                Text("More ways to send").bFont(.headline).foregroundStyle(BColor.textPrimary)
                ScrollView(.horizontal) {
                    HStack(spacing: BSpacing.sm) {
                        ForEach(moreServices) { service in
                            Button { onAction(.service(service)) } label: {
                                VStack(spacing: BSpacing.xs) {
                                    Ph(service.icon, .regular, size: 22).foregroundStyle(BColor.accent)
                                        .frame(width: 56, height: 56)
                                        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
                                    Text(service.title).bFont(.caption).foregroundStyle(BColor.textPrimary)
                                        .lineLimit(1).minimumScaleFactor(0.8).frame(width: 76)
                                }
                            }
                            .buttonStyle(.plain)
                        }
                    }
                }
                .scrollIndicators(.hidden)
            }
        }
    }

    // MARK: Activity

    private static let activityLimit = 3

    private var activity: some View {
        VStack(alignment: .leading, spacing: BSpacing.sm) {
            HStack {
                Text("Activity").bFont(.headline).foregroundStyle(BColor.textPrimary)
                Spacer()
                if send.transfers.count > Self.activityLimit {
                    Button { onAction(.allActivity) } label: {
                        Text("See all").bFont(.callout, weight: .semibold).foregroundStyle(BColor.accent)
                            .frame(minWidth: 44, minHeight: 44).contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }
            if send.transfers.isEmpty {
                VStack(spacing: BSpacing.sm) {
                    RouteIllustration(dotted: BColor.separator, plane: BColor.gold).frame(height: 56)
                    Text("No transfers yet").bFont(.headline).foregroundStyle(BColor.textPrimary)
                    Text("Send your first transfer and its receipt will show up here.")
                        .bFont(.callout).foregroundStyle(BColor.textSecondary).multilineTextAlignment(.center)
                }
                .frame(maxWidth: .infinity)
                .padding(.vertical, BSpacing.lg)
            } else {
                VStack(spacing: 0) {
                    ForEach(send.transfers.prefix(Self.activityLimit)) { transfer in
                        TransferRow(transfer: transfer) { onAction(.openTransfer(transfer)) }
                    }
                }
            }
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

private extension Money {
    func formatted(in locale: Locale, fractionDigits: Int) -> String {
        majorUnits.formatted(.currency(code: currency).locale(locale).precision(.fractionLength(fractionDigits)))
    }
}
