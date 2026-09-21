import BorderlessNetworking
import Foundation

/// The words and times shown while a transfer is being checked. Pure, so the
/// rules that matter are tested: timelines read sensibly, and the copy never
/// says why (that could amount to tipping off).
enum ReviewPresentation {
    /// How long a sender can expect to wait, in one plain sentence.
    static func timeline(for review: TransferReview, now: Date = .now, locale: Locale) -> String {
        switch review.stage {
        case .checking:
            return String(localized: "Usually a few minutes.", locale: locale)
        case .needsInformation:
            return String(localized: "Answer now to keep things moving. We usually reply within a day.", locale: locale)
        case .reviewing:
            let latest = review.expectedBy.formatted(.dateTime.weekday(.abbreviated).day().month(.abbreviated).locale(locale))
            return String(localized: "We expect to finish by \(latest), usually sooner.", locale: locale)
        }
    }

    /// "Updated 5 minutes ago", or "Updated just now".
    static func updated(_ review: TransferReview, now: Date = .now, locale: Locale) -> String {
        let seconds = now.timeIntervalSince(review.updatedAt)
        if seconds < 60 { return String(localized: "Updated just now", locale: locale) }
        let formatter = RelativeDateTimeFormatter()
        formatter.locale = locale
        formatter.unitsStyle = .full
        return String(localized: "Updated \(formatter.localizedString(for: review.updatedAt, relativeTo: now))", locale: locale)
    }
}
