import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Everything Home can ask the shell to do. Anything that is not the Send
/// flow is a place that does not exist yet; the shell decides how to say so.
enum HomeAction: Equatable {
    case send(String?, to: Recipient? = nil, from: Currency = .eur)
    case addMoney(Currency)
    case convert(from: Currency)
    case addRecipient
    case verify
    case invite
    case notifications
    case service(HomeService)
    case help
    case allActivity
    case openTransfer(Transfer)
}

/// The Wave 2 "more ways to help" tiles. Each maps to launch features
/// #24-#31 and is gated by its own feature flag in the real build.
enum HomeService: String, CaseIterable, Identifiable {
    case bills, familyPot, recurring, rateAlerts, split
    var id: String { rawValue }

    var title: LocalizedStringKey {
        switch self {
        case .bills: "Pay a bill"
        case .familyPot: "Family pot"
        case .recurring: "Recurring"
        case .rateAlerts: "Rate alerts"
        case .split: "Split a send"
        }
    }

    var subtitle: LocalizedStringKey {
        switch self {
        case .bills: "School, medical, utilities"
        case .familyPot: "Chip in together"
        case .recurring: "Send on a schedule"
        case .rateAlerts: "Send at your rate"
        case .split: "Several people, one send"
        }
    }

    var icon: PhIcon {
        switch self {
        case .bills: .fileText
        case .familyPot: .users
        case .recurring: .clock
        case .rateAlerts: .bellRinging
        case .split: .arrowsSplit
        }
    }
}

/// Home, in the order a sender's attention runs: what needs me now, how much
/// will they get, who do I send to, what else can I do, what happened.
struct HomeView: View {
    let send: SendViewModel
    let verification: VerificationStatus
    var flags: FeatureFlags = .allOn
    let onAction: (HomeAction) -> Void

    @State private var amount = 100
    @State private var currency: Currency = .eur
    @AppStorage("hideBalances") private var hideBalances = false
    @AppStorage("accountFrozen") private var frozen = false
    @State private var dismissedBanners: Set<String> = []
    @Environment(\.locale) private var locale

    private var balances: [Balance] { flags.wallet ? send.state.balances : [] }
    private var sources: [Currency] {
        var list: [Currency] = [.eur]
        for balance in balances where balance.minorUnits > 0 && !list.contains(balance.currency) { list.append(balance.currency) }
        return list
    }

    private var funds: Int64 { balances.balance(in: currency) }
    private var sendMinor: Int64 { Int64(amount) * 100 }
    private var paysFromBalance: Bool { funds > 0 && funds >= sendMinor }
    /// Only EUR can be paid by bank; every other currency needs the balance.
    private var canFund: Bool { currency == .eur || paysFromBalance }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: BSpacing.lg) {
                topBar
                frozenNotice
                banner
                wallet
                liveTransfer
                calculator
                recipientsStrip
                services
                activity
                helpFooter
            }
            .padding(.horizontal, BSpacing.lg)
            .padding(.bottom, BSpacing.xl)
        }
        .scrollIndicators(.hidden)
        .background(BColor.background)
        .sensoryFeedback(.selection, trigger: amount)
        .onChange(of: currency) { _, new in amount = new.defaultPreset }
        .task {
            await send.loadRecipientsIfNeeded()
            await send.loadBalances()
            await send.loadHistoryIfNeeded()
        }
        .refreshable {
            await send.loadHistoryIfNeeded(force: true)
            await send.loadBalances()
        }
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
            HomeBannerView(banner: next, onAction: onAction) {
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
                Text(liveMessage).bFont(.callout)
                    .fontWeight(needsSender ? .semibold : .regular)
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
        } else if flags.wallet && send.state.recipientsLoaded {
            // No balance yet: offer the wallet instead of hiding it.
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

    // MARK: Calculator

    /// Same arithmetic the quote service uses, so the card never disagrees
    /// with the amount screen. The real quote is fetched when Send opens.
    private var quote: (fee: Money, receive: Money) {
        StubQuotesClient.compute(send: currency.money(sendMinor))
    }

    private var calculator: some View {
        VStack(spacing: BSpacing.md) {
            VStack(spacing: 0) {
                moneyRow(title: "You send", value: currency.money(sendMinor).formatted(in: locale, fractionDigits: 0), region: currency.regionCode, code: currency.code, emphasized: true, pickable: sources.count > 1)
                rateDivider
                moneyRow(title: "They receive", value: quote.receive.formatted(in: locale, fractionDigits: 0), region: "ET", code: "ETB", emphasized: false, pickable: false)
            }
            .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.lg))

            HStack(spacing: BSpacing.xs) {
                ForEach(currency.presets, id: \.self) { preset in
                    Button { amount = preset } label: {
                        Text(currency.money(Int64(preset) * 100).formatted(in: locale, fractionDigits: 0))
                            .bFont(.callout).monospacedDigit()
                            .foregroundStyle(amount == preset ? BColor.onInk : BColor.textPrimary)
                            .frame(maxWidth: .infinity, minHeight: 40)
                            .background(amount == preset ? BColor.ink : BColor.surface, in: Capsule())
                    }
                    .buttonStyle(.plain)
                    .accessibilityAddTraits(amount == preset ? .isSelected : [])
                }
            }

            PrimaryButton("Send money", icon: .paperPlaneTilt) { onAction(.send(String(amount), from: currency)) }
                .disabled(!canFund || frozen)

            fundingNote
        }
    }

    /// How this transfer is paid, or why it can't be yet.
    private var fundingNote: some View {
        let danger = !canFund
        let text: LocalizedStringKey = paysFromBalance
            ? "Paid from your \(currency.code) balance. No hidden markup."
            : danger ? "Not enough \(currency.code). You have \(currency.money(funds).formatted(in: locale))."
            : "Rate locked when you continue. No hidden markup."
        return HStack(spacing: BSpacing.xs) {
            Ph(danger ? .warningCircle : .lock, .fill, size: 14)
            Text(text).bFont(.caption)
        }
        .foregroundStyle(danger ? BColor.danger : BColor.textSecondary)
        .frame(maxWidth: .infinity)
    }

    private func moneyRow(title: LocalizedStringKey, value: String, region: String, code: String, emphasized: Bool, pickable: Bool) -> some View {
        HStack(alignment: .center) {
            VStack(alignment: .leading, spacing: BSpacing.xxs) {
                Text(title).bFont(.callout).foregroundStyle(BColor.textSecondary)
                Text(value).bFont(.largeTitle).monospacedDigit()
                    .foregroundStyle(emphasized ? BColor.textPrimary : BColor.accent)
                    .minimumScaleFactor(0.6).lineLimit(1)
                    .contentTransition(.numericText())
                    .animation(.snappy, value: value)
            }
            Spacer(minLength: BSpacing.sm)
            let pill = HStack(spacing: BSpacing.xs) {
                FlagIcon(regionCode: region, size: 24)
                Text(code).bFont(.headline).foregroundStyle(BColor.textPrimary)
                if pickable { Ph(.caretDown, .bold, size: 12).foregroundStyle(BColor.textSecondary) }
            }
            .padding(.horizontal, BSpacing.sm)
            .frame(minHeight: 40)
            .background(BColor.background, in: Capsule())
            if pickable {
                Menu {
                    ForEach(sources) { source in
                        Button { currency = source } label: {
                            let held = balances.balance(in: source)
                            Text(held > 0 ? "\(source.code) · \(source.money(held).formatted(in: locale))" : "\(source.code) · bank transfer")
                        }
                    }
                } label: { pill }
                .accessibilityLabel(Text("Currency to send from"))
            } else {
                pill
            }
        }
        .padding(BSpacing.md)
        .accessibilityElement(children: .combine)
    }

    /// The rate and fee sit on the seam between the two amounts, as Wise does.
    private var rateDivider: some View {
        ZStack {
            Rectangle().fill(BColor.separator).frame(height: 1)
            Text("1 \(currency.code) = \(StubQuotesClient.rate(for: currency.code).formatted(.number.precision(.fractionLength(0...1)).locale(locale))) ETB · \(quote.fee.formatted(in: locale)) fee")
                .bFont(.caption).foregroundStyle(BColor.textSecondary)
                .padding(.horizontal, BSpacing.sm).padding(.vertical, BSpacing.xxs)
                .background(BColor.background, in: Capsule())
                .overlay(Capsule().strokeBorder(BColor.separator, lineWidth: 1))
        }
        .padding(.horizontal, BSpacing.md)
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
                        Button { onAction(.send(String(amount), to: recipient, from: currency)) } label: {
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
                    }
                }
            }
            .scrollIndicators(.hidden)
        }
    }

    private func initials(_ name: String) -> String {
        name.split(separator: " ").prefix(2).compactMap(\.first).map(String.init).joined().uppercased()
    }

    // MARK: Services

    @ViewBuilder private var services: some View {
        let enabled = HomeService.allCases.filter(flags.services.contains)
        if !enabled.isEmpty {
        VStack(alignment: .leading, spacing: BSpacing.sm) {
            Text("More ways to help").bFont(.headline).foregroundStyle(BColor.textPrimary)
            LazyVGrid(columns: [GridItem(.flexible(), spacing: BSpacing.sm), GridItem(.flexible())], spacing: BSpacing.sm) {
                ForEach(enabled) { service in
                    Button { onAction(.service(service)) } label: {
                        VStack(alignment: .leading, spacing: BSpacing.xs) {
                            Ph(service.icon, .fill, size: 22).foregroundStyle(BColor.accent)
                            Text(service.title).bFont(.headline).foregroundStyle(BColor.textPrimary)
                            Text(service.subtitle).bFont(.caption).foregroundStyle(BColor.textSecondary)
                                .multilineTextAlignment(.leading)
                        }
                        .frame(maxWidth: .infinity, minHeight: 96, alignment: .topLeading)
                        .cardStyle()
                    }
                    .buttonStyle(.plain)
                }
            }
        }
        }
    }

    // MARK: Activity

    private static let activityLimit = 4

    private var activity: some View {
        VStack(alignment: .leading, spacing: BSpacing.sm) {
            HStack {
                Text("Activity").bFont(.headline).foregroundStyle(BColor.textPrimary)
                Spacer()
                if send.transfers.count > Self.activityLimit {
                    Button { onAction(.allActivity) } label: {
                        Text("See all").bFont(.callout).fontWeight(.semibold).foregroundStyle(BColor.accent).frame(minHeight: 32)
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
                ActivitySummary(transfers: send.transfers)
                VStack(spacing: 0) {
                    ForEach(send.transfers.prefix(Self.activityLimit)) { transfer in
                        TransferRow(transfer: transfer) { onAction(.openTransfer(transfer)) }
                    }
                }
            }
        }
    }

    // MARK: Help

    /// The promise from the briefing: a human when it matters. Always one tap
    /// away, and a quiet reminder about scams, which is where senders lose money.
    private var helpFooter: some View {
        VStack(spacing: BSpacing.sm) {
            Button { onAction(.help) } label: {
                HStack(spacing: BSpacing.sm) {
                    Ph(.shieldCheck, .fill, size: 22).foregroundStyle(BColor.accent)
                    VStack(alignment: .leading, spacing: BSpacing.xxs) {
                        Text("Talk to a person").bFont(.headline).foregroundStyle(BColor.textPrimary)
                        Text("Chat, help center, or report a problem.").bFont(.callout).foregroundStyle(BColor.textSecondary)
                    }
                    Spacer(minLength: 0)
                    Ph(.caretRight, .bold, size: 14).foregroundStyle(BColor.textSecondary)
                }
                .cardStyle()
            }
            .buttonStyle(.plain)
            Text("We will never ask for your PIN or a code by message.")
                .bFont(.caption).foregroundStyle(BColor.textSecondary)
                .multilineTextAlignment(.center).frame(maxWidth: .infinity)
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
