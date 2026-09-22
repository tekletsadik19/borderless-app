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

struct HomeBannerView: View {
    let banner: HomeBanner
    /// One line (icon, title, action, dismiss) for promotions; the full card for what blocks sending.
    var compact = false
    let onAction: (HomeAction) -> Void
    let onDismiss: () -> Void

    var body: some View {
        if compact { compactBody } else { fullBody }
    }

    private var compactBody: some View {
        HStack(spacing: BSpacing.sm) {
            Ph(icon, iconWeight, size: 20).foregroundStyle(tint).accessibilityHidden(true)
            Text(title).bFont(.callout).fontWeight(.semibold).foregroundStyle(BColor.textPrimary).lineLimit(2)
            Spacer(minLength: BSpacing.xs)
            if let cta {
                Button { onAction(cta.action) } label: {
                    Text(cta.title).bFont(.callout).fontWeight(.semibold).foregroundStyle(BColor.accent)
                        .frame(minHeight: 44).contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
            Button(action: onDismiss) {
                Ph(.x, .bold, size: 14).foregroundStyle(BColor.textSecondary)
                    .frame(width: 44, height: 44).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(Text("Dismiss"))
        }
        // No filled shape: a quiet line, so it never competes with the balance.
        .overlay(alignment: .top) { Rectangle().fill(BColor.separator).frame(height: 1) }
        .overlay(alignment: .bottom) { Rectangle().fill(BColor.separator).frame(height: 1) }
    }

    private var fullBody: some View {
        HStack(alignment: .top, spacing: BSpacing.sm) {
            Ph(icon, iconWeight, size: 24)
                .foregroundStyle(tint)
                .frame(width: 32, height: 32)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: BSpacing.xxs) {
                Text(title).bFont(.headline).foregroundStyle(BColor.textPrimary)
                Text(message).bFont(.callout).foregroundStyle(BColor.textSecondary)
                    .fixedSize(horizontal: false, vertical: true)
                if let cta {
                    Button { onAction(cta.action) } label: {
                        Text(cta.title).bFont(.callout).fontWeight(.semibold).foregroundStyle(BColor.accent)
                            .frame(minHeight: 44, alignment: .leading)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }
            Spacer(minLength: 0)
            if banner.isDismissible {
                Button(action: onDismiss) {
                    Ph(.x, .bold, size: 14).foregroundStyle(BColor.textSecondary)
                        .frame(width: 44, height: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(Text("Dismiss"))
            }
        }
        .cardStyle()
    }

    private var icon: PhIcon {
        switch banner {
        case .verificationNeeded: .identificationCard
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
        if case .campaign = banner { BColor.gold } else { BColor.ink }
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
