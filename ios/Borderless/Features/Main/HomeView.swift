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
    /// The person's own profile, from their initials at the top of Home.
    case profile
    case invite
    case notifications
    case service(HomeService)
    /// Straight to adding money to Savings, optionally with an amount already typed.
    case savingsAdd(euros: Int?)
    case help
    case allActivity
    case openTransfer(Transfer)
    /// Opens the Chat Pay thread with this person, e.g. to answer a money request (#38).
    case openThread(Recipient)
}

/// The Wave 2 "more ways to help" tiles. Each maps to launch features
/// #24-#31 and is gated by its own feature flag in the real build.
enum HomeService: String, CaseIterable, Identifiable {
    case bills, familyPot, recurring, rateAlerts, split, card, savings
    var id: String { rawValue }

    var title: LocalizedStringKey {
        switch self {
        case .bills: "Pay a bill"
        case .familyPot: "Family pot"
        case .recurring: "Recurring"
        case .rateAlerts: "Rate alerts"
        case .split: "Split a send"
        case .card: "Card"
        case .savings: "Savings"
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
        case .savings: "Earn while it waits"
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
        case .savings: .piggyBank
        }
    }
}

/// Home, in the order a sender's attention runs: how much do I have and how
/// do I send it, what needs me now, who do I send to, what else can I do,
/// what happened. Offers come last.
struct HomeView: View {
    let send: SendViewModel
    let verification: VerificationStatus
    var flags: FeatureFlags = .allOn
    /// The one true freeze flag, owned by `AppModel` (see its doc comment).
    let frozen: Bool
    /// Who is signed in. Without a name there is no avatar: a stock silhouette says nothing.
    var firstName: String?
    var lastName: String?
    let onAction: (HomeAction) -> Void

    @State private var currency: Currency = .eur
    @AppStorage("hideBalances") private var hideBalances = false
    @State private var dismissedBanners: Set<String> = []
    @State private var pendingRequest: PendingMoneyRequest?
    @Environment(\.locale) private var locale

    private var balances: [Balance] { flags.wallet ? send.state.balances : [] }
    /// Wide enough for two columns: a landscape phone or an unfolded foldable.
    private static let twoColumnWidth: CGFloat = 760

    /// Savings, loaded once and reloaded when the wallet changes (a move changes both).
    @State private var savingsOverview: SavingsOverview?

    var body: some View {
        GeometryReader { proxy in
            ScrollView {
                if proxy.size.width >= Self.twoColumnWidth {
                    VStack(alignment: .leading, spacing: BSpacing.xl) {
                        topBar
                        HStack(alignment: .top, spacing: BSpacing.xl) {
                            VStack(alignment: .leading, spacing: BSpacing.xl) {
                                wallet
                                priority
                                campaignPromo
                            }
                            .frame(maxWidth: .infinity, alignment: .topLeading)
                            VStack(alignment: .leading, spacing: BSpacing.xl) {
                                recipientsStrip
                                servicesStrip
                                invitePromo
                                activity
                                savingsInvitation
                            }
                            .frame(maxWidth: .infinity, alignment: .topLeading)
                        }
                    }
                    .padding(.horizontal, BSpacing.lg)
                    .padding(.bottom, BSpacing.xl)
                } else {
                    VStack(alignment: .leading, spacing: BSpacing.xl) {
                        topBar
                        wallet
                        priority
                        campaignPromo
                        recipientsStrip
                        servicesStrip
                        invitePromo
                        activity
                        savingsInvitation
                    }
                    .padding(.horizontal, BSpacing.lg)
                    .padding(.bottom, BSpacing.xl)
                }
            }
            .scrollIndicators(.hidden)
            .refreshable {
                await send.loadHistoryIfNeeded(force: true)
                await send.loadBalances()
                await loadPendingRequest()
            }
        }
        .background(BColor.background)
        .task(id: balances) {
            guard flags.services.contains(.savings), !balances.isEmpty else { return }
            savingsOverview = try? await send.savingsClient.overview()
        }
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

    private var profileInitials: String? {
        let initials = ActivityFormat.initials([firstName, lastName].compactMap { $0 }.joined(separator: " "))
        return initials.isEmpty ? nil : initials
    }

    private var topBar: some View {
        HStack {
            HStack(spacing: BSpacing.sm) {
                if let initials = profileInitials {
                    Button { onAction(.profile) } label: {
                        Text(verbatim: initials).bFont(.headline).foregroundStyle(BColor.onInk)
                            .frame(width: BSize.avatar + 4, height: BSize.avatar + 4)
                            .background(BColor.ink, in: Circle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(Text("Your account"))
                }
                VStack(alignment: .leading, spacing: 0) {
                    if let firstName, !firstName.isEmpty {
                        Text("Selam").bFont(.callout).foregroundStyle(BColor.textSecondary)
                        Text(verbatim: firstName).bFont(.title).foregroundStyle(BColor.textPrimary).lineLimit(1)
                    } else {
                        Text("Selam").bFont(.title).foregroundStyle(BColor.textPrimary)
                    }
                }
                .accessibilityElement(children: .combine)
                .accessibilityAddTraits(.isHeader)
            }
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
            HStack(alignment: .center, spacing: BSpacing.sm) {
                HomeChip(icon: .arrowUUpLeft, weight: .fill, tint: BColor.gold)
                VStack(alignment: .leading, spacing: BSpacing.xxs) {
                    Text("\(pending.request.requesterName) asked for \(pending.request.amount.formatted(in: locale))")
                        .bFont(.headline).foregroundStyle(BColor.textPrimary)
                    Text(pending.request.purpose.title).bFont(.callout).foregroundStyle(BColor.textSecondary)
                }
                Spacer(minLength: 0)
                Ph(.caretRight, .bold, size: 14).foregroundStyle(BColor.textSecondary)
            }
            .padding(BSpacing.md)
            .homeCard()
        }
        .buttonStyle(.plain)
        .disabled(recipient == nil)
        .accessibilityElement(children: .combine)
        .accessibilityHint(Text("Opens the conversation to answer"))
    }

    private var currentBanner: HomeBanner? {
        HomeBanner.next(verification: verification, campaign: HomeCampaign.upcoming(), dismissed: dismissedBanners, flags: flags)
    }

    /// A holiday nudge to send sits just under the balance, next to Send.
    @ViewBuilder private var campaignPromo: some View {
        if let next = currentBanner, case .campaign = next, !frozen {
            HomeBannerView(banner: next, onAction: onAction) {
                withAnimation(.snappy) { _ = dismissedBanners.insert(next.id) }
            }
            .transition(.opacity)
        }
    }

    /// The invite is an offer, not a task: it waits below everything a sender
    /// came here to do, and goes away for good when dismissed.
    @ViewBuilder private var invitePromo: some View {
        if let next = currentBanner, case .invite = next, !frozen {
            HomeBannerView(banner: next, onAction: onAction) {
                withAnimation(.snappy) { _ = dismissedBanners.insert(next.id) }
            }
            .transition(.opacity)
        }
    }

    // MARK: Frozen

    /// A frozen account can't move money. Say so first, and where to undo it.
    @ViewBuilder private var frozenNotice: some View {
        if frozen {
            HStack(alignment: .center, spacing: BSpacing.sm) {
                Ph(.lock, .fill, size: 16).foregroundStyle(BColor.danger)
                    .frame(width: 32, height: 32).background(BColor.danger.opacity(0.12), in: Circle())
                    .accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 1) {
                    Text("Your account is frozen").bFont(.callout, weight: .semibold).foregroundStyle(BColor.textPrimary)
                    Text("Sending and adding money are paused. Unfreeze in Settings.")
                        .bFont(.caption).foregroundStyle(BColor.textSecondary).fixedSize(horizontal: false, vertical: true)
                }
                Spacer(minLength: 0)
            }
            .padding(.horizontal, BSpacing.sm + 4).padding(.vertical, BSpacing.sm)
            .homeCard(fill: BColor.danger.opacity(0.07))
            .accessibilityElement(children: .combine)
        }
    }

    // MARK: Banner

    @ViewBuilder private var banner: some View {
        let next = HomeBanner.next(verification: verification, campaign: HomeCampaign.upcoming(), dismissed: dismissedBanners, flags: flags)
        if let next {
            HomeBannerView(banner: next, onAction: onAction) {
                withAnimation(.snappy) { _ = dismissedBanners.insert(next.id) }
            }
            .transition(.opacity.combined(with: .move(edge: .top)))
        }
    }

    // MARK: Live transfer

    /// A transfer in flight is the one thing a sender opens the app to check, so
    /// it is the darkest card on the page, right under the balance.
    @ViewBuilder private var liveTransfer: some View {
        if let transfer = send.activeTransfer {
            let step = progressStep(transfer.status)
            let needsSender = transfer.review?.needsSender == true
            let liveMessage: LocalizedStringKey = needsSender ? "We need one thing from you to continue. Tap to answer." : liveText(transfer.status)
            Button { onAction(.openTransfer(transfer)) } label: {
                VStack(alignment: .leading, spacing: BSpacing.md) {
                    HStack(spacing: BSpacing.sm) {
                        Text(verbatim: initials(transfer.recipientName)).bFont(.headline).foregroundStyle(BColor.onInk)
                            .frame(width: 44, height: 44).background(BColor.onInk.opacity(0.16), in: Circle())
                            .accessibilityHidden(true)
                        VStack(alignment: .leading, spacing: 2) {
                            Text("On its way to \(transfer.recipientName)").bFont(.callout, weight: .semibold).foregroundStyle(BColor.onInk.opacity(0.75))
                            Text(transfer.receive.formatted(in: locale, fractionDigits: 0))
                                .bFont(.title).monospacedDigit().foregroundStyle(BColor.onInk)
                        }
                        Spacer(minLength: BSpacing.xs)
                        LiveDot(tint: needsSender ? BColor.gold : BColor.onInk)
                    }
                    HStack(spacing: BSpacing.xxs) {
                        ForEach(0..<4, id: \.self) { index in
                            Capsule().fill(index < step ? BColor.onInk : BColor.onInk.opacity(0.2)).frame(height: 6)
                        }
                    }
                    .accessibilityHidden(true)
                    Text(liveMessage).bFont(.callout, weight: needsSender ? .semibold : .regular)
                        .foregroundStyle(needsSender ? BColor.onInk : BColor.onInk.opacity(0.75))
                        .fixedSize(horizontal: false, vertical: true)
                }
                .padding(BSpacing.md)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(BColor.ink, in: RoundedRectangle(cornerRadius: BRadius.lg))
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

    // MARK: Savings

    /// The invitation to start saving: last on Home, so it never pushes down what a
    /// sender came to do. Once money is saved, the balance card by the wallet takes over.
    @ViewBuilder private var savingsInvitation: some View {
        if flags.services.contains(.savings), !balances.isEmpty {
            SavingsHomeCard(overview: savingsOverview, placement: .bottom, hidden: hideBalances,
                            onOpen: { onAction(.service(.savings)) }, onAdd: { onAction(.savingsAdd(euros: $0)) })
        }
    }

    // MARK: Wallet

    @ViewBuilder private var wallet: some View {
        if !balances.isEmpty {
            WalletCard(balances: balances, selected: $currency, hidden: $hideBalances, onAction: onAction)
            if flags.services.contains(.savings) {
                SavingsHomeCard(overview: savingsOverview, placement: .top, hidden: hideBalances,
                                onOpen: { onAction(.service(.savings)) }, onAdd: { onAction(.savingsAdd(euros: $0)) })
            }
        } else if flags.wallet && !send.state.balancesLoaded {
            // The balance hasn't answered yet: say so, don't imply it's empty.
            walletSkeleton
        } else if flags.wallet {
            // Loaded and genuinely empty: sending stays the main action; the wallet is offered, not hidden.
            PrimaryButton("Send money", icon: .paperPlaneTilt) { onAction(.send(nil, from: currency)) }
                .disabled(frozen)
            Button { onAction(.addMoney(.eur)) } label: {
                HStack(spacing: BSpacing.sm) {
                    HomeChip(icon: .plus, weight: .bold, tint: BColor.accent)
                    VStack(alignment: .leading, spacing: BSpacing.xxs) {
                        Text("Add money").bFont(.headline).foregroundStyle(BColor.textPrimary)
                        Text("Hold euros in your wallet and send in one tap.").bFont(.callout).foregroundStyle(BColor.textSecondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    Spacer(minLength: 0)
                    Ph(.caretRight, .bold, size: 14).foregroundStyle(BColor.textSecondary)
                }
                .padding(BSpacing.md)
                .homeCard()
            }
            .buttonStyle(.plain)
        }
    }

    /// Same shape as the real balance card (total, currency chips, the three
    /// actions), so nothing jumps when it swaps in.
    private var walletSkeleton: some View {
        VStack(alignment: .leading, spacing: BSpacing.md) {
            VStack(alignment: .leading, spacing: BSpacing.xs) {
                SkeletonBlock(width: 96, height: 14, radius: 5)
                SkeletonBlock(width: 190, height: 44, radius: 10)
            }
            HStack(spacing: BSpacing.xs) {
                SkeletonBlock(width: 78, height: 44, radius: 22)
                SkeletonBlock(width: 64, height: 44, radius: 22)
                SkeletonBlock(width: 92, height: 44, radius: 22)
            }
            SkeletonBlock(height: 52, radius: 26)
            HStack(spacing: BSpacing.sm) {
                SkeletonBlock(height: 56, radius: BRadius.md)
                SkeletonBlock(height: 56, radius: BRadius.md)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text("Loading your balance"))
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
                            VStack(spacing: BSpacing.xs) {
                                SkeletonBlock(height: 56, circle: true)
                                SkeletonBlock(width: 44, height: 10, radius: 4)
                            }
                            .frame(width: 64)
                        }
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
            if send.transfers.isEmpty && !send.historyLoaded {
                // Not "no transfers": we simply haven't heard back yet.
                VStack(spacing: BSpacing.sm) {
                    ForEach(0..<3, id: \.self) { _ in
                        HStack(spacing: BSpacing.sm) {
                            SkeletonBlock(height: 44, circle: true)
                            VStack(alignment: .leading, spacing: BSpacing.xs) {
                                SkeletonBlock(width: 120, height: 14, radius: 5)
                                SkeletonBlock(width: 80, height: 10, radius: 4)
                            }
                            Spacer(minLength: 0)
                            SkeletonBlock(width: 64, height: 14, radius: 5)
                        }
                        .frame(minHeight: 56)
                    }
                }
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(Text("Loading your activity"))
            } else if send.transfers.isEmpty {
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

/// A small pulsing dot: this card is live, it updates by itself. Still when
/// Reduce Motion is on.
private struct LiveDot: View {
    let tint: Color
    @State private var pulsing = false
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        ZStack {
            Circle().fill(tint.opacity(0.35)).frame(width: 18, height: 18)
                .scaleEffect(pulsing ? 1 : 0.4).opacity(pulsing ? 0 : 1)
            Circle().fill(tint).frame(width: 8, height: 8)
        }
        .frame(width: 18, height: 18)
        .accessibilityHidden(true)
        .onAppear {
            guard !reduceMotion else { return }
            withAnimation(.easeOut(duration: 1.6).repeatForever(autoreverses: false)) { pulsing = true }
        }
    }
}
