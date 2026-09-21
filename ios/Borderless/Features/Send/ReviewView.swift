import BorderlessNetworking
import BorderlessUI
import SwiftUI

struct ReviewView: View {
    let model: SendViewModel
    @Environment(\.locale) private var locale

    var body: some View {
        let state = model.state
        ScreenScaffold(title: "Review your transfer") {
            if let quote = state.lockedQuote, let recipient = state.selected {
                VStack(alignment: .leading, spacing: BSpacing.md) {
                    VStack(spacing: BSpacing.sm) {
                        line("You send", quote.send.formatted(in: locale), emphasized: true)
                        line("Fee", quote.fee.formatted(in: locale))
                        line("Amount converted", Money(minorUnits: quote.send.minorUnits - quote.fee.minorUnits, currency: quote.send.currency).formatted(in: locale))
                        line("Exchange rate", "1 \(quote.send.currency) = \(quote.rate.formatted(.number.precision(.fractionLength(2)).locale(locale))) ETB")
                        Divider().overlay(BColor.separator)
                        line("They receive", quote.receive.formatted(in: locale), emphasized: true)
                    }
                    .cardStyle()

                    HStack(spacing: BSpacing.sm) {
                        Circle().fill(BColor.surface).frame(width: 44, height: 44)
                            .overlay(Text(recipient.initials).font(.system(size: 16, weight: .semibold)).foregroundStyle(BColor.textPrimary))
                        VStack(alignment: .leading, spacing: BSpacing.xxs) {
                            Text(recipient.displayName).bFont(.headline).foregroundStyle(BColor.textPrimary)
                            Text("\(recipient.resolvedName) · \(recipient.maskedAccount)").bFont(.caption).foregroundStyle(BColor.textSecondary)
                        }
                        Spacer()
                    }
                    lockBanner(state)
                    SendFailureBanner(failure: state.failure)
                }
            }
        } footer: {
            let expired = state.lockRemaining(now: Date()) == .zero
            PrimaryButton(
                "Send \(state.lockedQuote?.send.formatted(in: locale) ?? "")",
                isLoading: state.isBusy
            ) { model.send(.confirmSend) }
                .disabled(expired)
        }
    }

    private func line(_ title: LocalizedStringKey, _ value: String, emphasized: Bool = false) -> some View {
        HStack {
            Text(title).bFont(emphasized ? .headline : .callout).foregroundStyle(emphasized ? BColor.textPrimary : BColor.textSecondary)
            Spacer()
            Text(value).bFont(emphasized ? .headline : .callout).foregroundStyle(BColor.textPrimary).monospacedDigit()
        }
    }

    private func lockBanner(_ state: SendState) -> some View {
        TimelineView(.periodic(from: .now, by: 1)) { context in
            let remaining = state.lockRemaining(now: context.date)
            HStack(spacing: BSpacing.xs) {
                Ph(remaining == .zero ? .warning : .lock, .fill, size: 18)
                    .foregroundStyle(remaining == .zero ? BColor.danger : BColor.accent)
                if remaining == .zero {
                    Text("Rate expired").bFont(.callout).foregroundStyle(BColor.danger)
                } else {
                    Text("Rate locked for \(Self.clock(remaining))").bFont(.callout).foregroundStyle(BColor.textSecondary)
                }
                Spacer()
            }
        }
    }

    static func clock(_ duration: Duration) -> String {
        let seconds = Int(duration.components.seconds.magnitude) + (duration.components.attoseconds > 0 ? 1 : 0)
        return String(format: "%d:%02d", seconds / 60, seconds % 60)
    }
}
