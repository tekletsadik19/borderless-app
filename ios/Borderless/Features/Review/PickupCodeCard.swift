import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// The pickup code for a cash-pickup transfer (#45): what the recipient
/// shows, with ID, at the agent location. `Transfer.status` stays the
/// same terminal values every transfer uses (`completed` once the money
/// is available) — this card is what turns that into "ready for pickup"
/// in plain language, rather than a new status value only this one
/// payout kind would ever reach.
struct PickupCodeCard: View {
    let code: String
    let isReady: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: BSpacing.sm) {
            HStack(spacing: BSpacing.sm) {
                Ph(.identificationCard, .fill, size: 22).foregroundStyle(isReady ? BColor.success : BColor.gold)
                Text(isReady ? "Ready for pickup" : "Will be ready for pickup").bFont(.headline).foregroundStyle(BColor.textPrimary)
            }
            Text(verbatim: code).bFont(.title).monospacedDigit().foregroundStyle(BColor.textPrimary)
                .accessibilityLabel(Text("Pickup code \(code.map(String.init).joined(separator: " "))"))
            Text("Share this code with them. They'll need it and photo ID at the pickup location.")
                .bFont(.caption).foregroundStyle(BColor.textSecondary).fixedSize(horizontal: false, vertical: true)
        }
        .padding(BSpacing.md)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
        .accessibilityElement(children: .combine)
    }
}
