import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// A diaspora holiday worth a nudge to send something home.
struct HomeCampaign: Equatable {
    let id: String
    let title: LocalizedStringKey
    let date: Date

    /// Days before the holiday the banner starts showing.
    static let lead = 10

    /// Genna, Fasika, Meskel and Enkutatash on the Gregorian calendar.
    /// Data, not logic: extend the table each year (or serve it remotely).
    private static let table: [(id: String, title: LocalizedStringKey, y: Int, m: Int, d: Int)] = [
        ("meskel-2026", "Meskel is coming", 2026, 9, 27),
        ("genna-2027", "Genna is coming", 2027, 1, 7),
        ("fasika-2027", "Fasika is coming", 2027, 5, 2),
        ("enkutatash-2027", "Enkutatash is coming", 2027, 9, 12),
    ]

    static func upcoming(now: Date = .now, calendar: Calendar = .current) -> HomeCampaign? {
        for entry in table {
            guard let date = calendar.date(from: DateComponents(year: entry.y, month: entry.m, day: entry.d)) else { continue }
            let days = calendar.dateComponents([.day], from: calendar.startOfDay(for: now), to: date).day ?? -1
            if (0...lead).contains(days) { return HomeCampaign(id: entry.id, title: entry.title, date: date) }
        }
        return nil
    }
}

/// At most one banner is ever on screen. Anything that blocks sending wins;
/// promotions only appear when nothing needs the user's attention, and can
/// be dismissed.
enum HomeBanner: Equatable {
    case verificationNeeded
    case verificationPending
    case campaign(HomeCampaign)
    case invite

    var isDismissible: Bool {
        switch self {
        case .campaign, .invite: true
        case .verificationNeeded, .verificationPending: false
        }
    }

    var id: String {
        switch self {
        case .verificationNeeded: "verify"
        case .verificationPending: "verifying"
        case .campaign(let campaign): campaign.id
        case .invite: "invite"
        }
    }

    static func next(verification: VerificationStatus, campaign: HomeCampaign?, dismissed: Set<String>, flags: FeatureFlags = .allOn) -> HomeBanner? {
        switch verification {
        case .pending: return .verificationPending
        case .verified: break
        default: return .verificationNeeded
        }
        if flags.holidayCampaigns, let campaign, !dismissed.contains(campaign.id) { return .campaign(campaign) }
        return flags.referral && !dismissed.contains("invite") ? .invite : nil
    }
}

extension View {
    /// The one card shape below Home's balance: a request, a freeze notice, a
    /// prompt and an invite differ only in their fill and edge.
    func homeCard(fill: Color = BColor.surface, border: Color = .clear) -> some View {
        frame(maxWidth: .infinity, alignment: .leading)
            .background(fill, in: RoundedRectangle(cornerRadius: BRadius.lg))
            .overlay(RoundedRectangle(cornerRadius: BRadius.lg).strokeBorder(border, lineWidth: 1))
    }
}

/// The icon every Home card leads with: a tinted rounded square, so a
/// verification prompt, a family request and an invite read as one family.
struct HomeChip: View {
    let icon: PhIcon
    var weight: PhWeight = .regular
    let tint: Color

    var body: some View {
        Ph(icon, weight, size: 22)
            .foregroundStyle(tint)
            .frame(width: 44, height: 44)
            .background(tint.opacity(0.14), in: RoundedRectangle(cornerRadius: 12))
            .accessibilityHidden(true)
    }
}

/// What can wait below the balance is a quiet tap-anywhere row you can
/// dismiss; what blocks sending is a full card with its own button.
struct HomeBannerView: View {
    let banner: HomeBanner
    let onAction: (HomeAction) -> Void
    let onDismiss: () -> Void

    var body: some View {
        if banner.isDismissible { promo } else { blocking }
    }

    /// Verification: the one card with colour. Blue and confident, two small
    /// chips for what is needed, one white button, and why it is safe.
    @ViewBuilder private var blocking: some View {
        if banner == .verificationNeeded {
            VStack(alignment: .leading, spacing: BSpacing.sm) {
                HStack(spacing: BSpacing.sm) {
                    Ph(.shieldCheck, .fill, size: 18).foregroundStyle(.white)
                        .frame(width: 36, height: 36).background(Color.white.opacity(0.18), in: Circle())
                        .accessibilityHidden(true)
                    VStack(alignment: .leading, spacing: 1) {
                        Text("Verify your identity").bFont(.headline).foregroundStyle(BColor.onHero)
                        Text("A photo of your ID and a quick selfie. Encrypted, and only used to verify you.")
                            .bFont(.caption).foregroundStyle(BColor.onHeroMuted).fixedSize(horizontal: false, vertical: true)
                    }
                }
                if let cta {
                    Button { onAction(cta.action) } label: {
                        Text(cta.title).bFont(.callout, weight: .semibold).foregroundStyle(BColor.accentEnd)
                            .frame(maxWidth: .infinity, minHeight: 40)
                            .background(Color.white, in: Capsule())
                    }
                    .buttonStyle(.plain)
                }
            }
            .padding(BSpacing.sm + 4)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(BGradient.hero, in: RoundedRectangle(cornerRadius: BRadius.md))
        } else {
            HStack(alignment: .center, spacing: BSpacing.sm) {
                HomeChip(icon: icon, weight: iconWeight, tint: tint)
                texts
            }
            .padding(BSpacing.md)
            .homeCard()
        }
    }

    /// The close button sits over the corner, so the row keeps its full width
    /// and the text leaves room for it instead of running under it.
    private var promo: some View {
        ZStack(alignment: .topTrailing) {
            Button { if let cta { onAction(cta.action) } } label: {
                HStack(alignment: .center, spacing: BSpacing.sm) {
                    HomeChip(icon: icon, weight: iconWeight, tint: tint)
                    texts
                }
                .padding(BSpacing.md)
                .padding(.trailing, BSpacing.md)
                .homeCard()
            }
            .buttonStyle(.plain)
            .accessibilityHint(Text(cta?.title ?? ""))
            Button(action: onDismiss) {
                Ph(.x, .bold, size: 12).foregroundStyle(BColor.textSecondary)
                    .frame(width: 44, height: 44).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(Text("Dismiss"))
        }
    }

    private var texts: some View {
        VStack(alignment: .leading, spacing: BSpacing.xxs) {
            Text(title).bFont(.headline).foregroundStyle(BColor.textPrimary)
            Text(message).bFont(.callout).foregroundStyle(BColor.textSecondary)
                .fixedSize(horizontal: false, vertical: true)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .combine)
    }

    private var icon: PhIcon {
        switch banner {
        case .verificationNeeded: .shieldCheck
        case .verificationPending: .clock
        case .campaign: .star
        case .invite: .users
        }
    }

    private var iconWeight: PhWeight {
        switch banner {
        case .verificationPending, .campaign: .fill
        default: .regular
        }
    }

    private var tint: Color {
        switch banner {
        case .verificationPending, .campaign: BColor.gold
        case .verificationNeeded, .invite: BColor.accent
        }
    }

    private var title: LocalizedStringKey {
        switch banner {
        case .verificationNeeded: "Verify your identity"
        case .verificationPending: "We're reviewing your documents"
        case .campaign(let campaign): campaign.title
        case .invite: "Bring your family along"
        }
    }

    private var message: LocalizedStringKey {
        switch banner {
        case .verificationNeeded: "It takes a few minutes and is needed before your first transfer."
        case .verificationPending: "This usually takes up to a day. We'll notify you as soon as it's done."
        case .campaign: "Send something home in time. You'll see the exact birr amount before you pay."
        case .invite: "Invite family and friends to send home the transparent way."
        }
    }

    private var cta: (title: LocalizedStringKey, action: HomeAction)? {
        switch banner {
        case .verificationNeeded: ("Verify now", .verify)
        case .verificationPending: nil
        case .campaign: ("Send now", .send(nil))
        case .invite: ("Invite", .invite)
        }
    }
}
