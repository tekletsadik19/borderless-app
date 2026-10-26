import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Live transfer status in plain language: what is happening now, and a
/// four-step timeline. The same view renders success, a slow safety check,
/// and a failed payout that was refunded.
struct TrackerView: View {
    let model: SendViewModel
    let onDone: () -> Void
    @Environment(\.locale) private var locale
    @State private var confirmsCancel = false
    @State private var answering = false
    @State private var showsSupport = false
    @State private var showsChat = false

    private typealias Stage = TrackerStage
    private typealias Mark = TrackerMark

    var body: some View {
        let state = model.state
        if let transfer = state.transfer {
            ScreenScaffold(title: nil) {
                ScrollView {
                    VStack(spacing: BSpacing.lg) {
                        header(transfer)
                        if transfer.status == .complianceReview, let review = transfer.review {
                            ReviewStatusCard(review: review, onAnswer: { answering = true }, onTalk: { showsChat = true })
                        }
                        summary(transfer)
                        VStack(alignment: .leading, spacing: 0) {
                            ForEach(Stage.allCases, id: \.self) { stage in
                                timelineRow(stage, mark: mark(stage, transfer.status), transfer: transfer, isLast: stage == .delivered)
                            }
                        }
                        .padding(BSpacing.md)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
                    }
                    .padding(.bottom, BSpacing.lg)
                }
                .scrollIndicators(.hidden)
                .animation(.smooth, value: transfer.status)
                .sensoryFeedback(trigger: transfer.status) { _, new in feedback(for: new) }
            } footer: {
                VStack(spacing: BSpacing.xxs) {
                    if state.failure == .cancelTooLate { SendFailureBanner(failure: state.failure) }
                    PrimaryButton("Done", style: transfer.status.isTerminal ? .primary : .secondary) { finish() }
                    if transfer.status.canCancel {
                        quietButton("Cancel transfer", tint: BColor.danger, isLoading: state.isBusy) { confirmsCancel = true }
                    } else if transfer.status == .failed || transfer.status == .refunded {
                        quietButton("Report a problem", tint: BColor.accent) { showsSupport = true }
                    }
                }
            }
            .sheet(isPresented: $answering) {
                SourceOfFundsSheet { response in await model.submitReview(transfer, response) }
            }
            .sheet(isPresented: $showsChat) {
                ChatView(model: ChatViewModel(transferID: transfer.id, transferSummary: ChatViewModel.summary(of: transfer)))
            }
            .sheet(isPresented: $showsSupport) {
                ReportProblemView(transfers: model.transfers, prefill: transfer)
            }
            .confirmationDialog("Cancel this transfer?", isPresented: $confirmsCancel, titleVisibility: .visible) {
                Button("Cancel transfer", role: .destructive) { model.send(.cancelTransfer) }
                Button("Keep sending", role: .cancel) {}
            } message: {
                Text(refundNote(transfer))
            }
        }
    }

    /// Haptics only on the moments that matter: delivered, and trouble.
    private func feedback(for status: TransferStatus) -> SensoryFeedback? {
        switch status {
        case .completed: .success
        case .failed, .refunded: .warning
        case .complianceReview, .payInPending, .payInSettled, .payoutPending: .impact(weight: .light)
        default: nil
        }
    }

    private func refundNote(_ transfer: Transfer) -> LocalizedStringKey {
        switch transfer.payIn {
        case .wallet, .none: "You'll get the full amount back in your balance straight away."
        case .card: "You'll get the full amount back on your card, usually within 3 to 5 business days."
        case .bank: "You'll get the full amount back in your bank, usually within 1 to 3 business days."
        }
    }

    private func finish() {
        model.reset()
        onDone()
    }

    // MARK: header

    private func header(_ transfer: Transfer) -> some View {
        VStack(spacing: BSpacing.md) {
            statusIcon(transfer.status)
            // While a review card is showing it already says this, in more detail.
            if !(transfer.status == .complianceReview && transfer.review != nil) {
                VStack(spacing: BSpacing.xs) {
                    Text(headline(transfer)).bFont(.largeTitle).foregroundStyle(BColor.textPrimary)
                    Text(detail(transfer)).bFont(.body).foregroundStyle(BColor.textSecondary)
                }
                .multilineTextAlignment(.center)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityElement(children: .combine)
                .accessibilityAddTraits(.updatesFrequently)
            }
        }
    }

    @ViewBuilder
    private func statusIcon(_ status: TransferStatus) -> some View {
        if status == .completed {
            SuccessBadge(size: 72)
        } else {
            neutralStatusIcon(status)
        }
    }

    @ViewBuilder
    private func neutralStatusIcon(_ status: TransferStatus) -> some View {
        let (icon, color): (PhIcon, Color) = switch status {
        case .completed: (.check, BColor.success)
        case .failed, .refunded: (.arrowUUpLeft, BColor.danger)
        case .cancelled: (.x, BColor.textSecondary)
        default: (.paperPlaneTilt, BColor.accent)
        }
        Circle().fill(color.opacity(0.12)).frame(width: 88, height: 88)
            .overlay {
                if status.isTerminal {
                    Ph(icon, .bold, size: 36).foregroundStyle(color)
                } else {
                    ProgressView().controlSize(.large)
                }
            }
            .accessibilityHidden(true)
    }

    private func headline(_ transfer: Transfer) -> LocalizedStringKey {
        switch transfer.status {
        case .quoteReserved: "Getting things ready"
        case .complianceReview:
            switch transfer.review?.stage {
            case .needsInformation: "We need one thing from you"
            case .reviewing: "Thanks. We're looking at it"
            default: "Running a quick safety check"
            }
        case .payInPending: "Collecting your payment"
        case .payInSettled: "Payment received"
        case .payoutPending: "Sending to \(transfer.recipientName)"
        case .completed: "Delivered"
        case .cancelled: "Transfer cancelled"
        case .failed, .refunded: "Couldn't complete"
        }
    }

    private func detail(_ transfer: Transfer) -> LocalizedStringKey {
        switch transfer.status {
        case .quoteReserved: "We're setting up your transfer."
        case .complianceReview:
            switch transfer.review?.stage {
            case .needsInformation: "Your transfer is paused until you answer."
            case .reviewing: "You don't need to do anything else. We'll update you here."
            default: "This is routine. Larger amounts can take a little longer."
            }
        case .payInPending: "We're taking the money from your account."
        case .payInSettled: "Your money is on its way."
        case .payoutPending: "Your money is being paid out now."
        case .completed: "\(transfer.recipientName) has received \(transfer.receive.formatted(in: locale))."
        case .cancelled: refundNote(transfer)
        case .failed, .refunded: "The payout didn't go through. Your money has been returned to you."
        }
    }

    /// Who and how much, so the sender never has to remember what they just sent.
    private func summary(_ transfer: Transfer) -> some View {
        VStack(spacing: BSpacing.sm) {
            row("To", Text(verbatim: transfer.recipientName))
            row("You send", Text(verbatim: transfer.send.formatted(in: locale)).monospacedDigit())
            row("They receive", Text(verbatim: transfer.receive.formatted(in: locale)).monospacedDigit())
        }
        .cardStyle()
    }

    private func row(_ title: LocalizedStringKey, _ value: Text) -> some View {
        HStack {
            Text(title).bFont(.callout).foregroundStyle(BColor.textSecondary)
            Spacer(minLength: BSpacing.xs)
            value.bFont(.callout, weight: .semibold).foregroundStyle(BColor.textPrimary)
        }
    }

    private func quietButton(_ title: LocalizedStringKey, tint: Color, isLoading: Bool = false, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Group {
                if isLoading { ProgressView() } else { Text(title).bFont(.headline).foregroundStyle(tint) }
            }
            .frame(maxWidth: .infinity, minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    // MARK: timeline

    private func mark(_ stage: Stage, _ status: TransferStatus) -> Mark {
        TrackerTimeline.mark(stage, for: status)
    }

    private func timelineRow(_ stage: Stage, mark: Mark, transfer: Transfer, isLast: Bool) -> some View {
        HStack(alignment: .top, spacing: BSpacing.md) {
            VStack(spacing: 0) {
                ZStack {
                    Circle().fill(fill(mark)).frame(width: 28, height: 28)
                    Circle().strokeBorder(mark == .pending ? BColor.separator : Color.clear, lineWidth: 2).frame(width: 28, height: 28)
                    switch mark {
                    case .done: Ph(.check, .bold, size: 14).foregroundStyle(BColor.onAccent)
                    case .failed: Ph(.x, .bold, size: 14).foregroundStyle(BColor.onInk)
                    case .active: Circle().fill(BColor.onAccent).frame(width: 8, height: 8)
                    case .pending: EmptyView()
                    }
                }
                if !isLast {
                    Rectangle().fill(mark == .done ? BColor.accent : BColor.separator).frame(width: 2).frame(minHeight: 28)
                        .animation(.smooth, value: mark)
                }
            }
            Text(label(stage, transfer))
                .bFont(mark == .active ? .headline : .body)
                .foregroundStyle(mark == .pending ? BColor.textSecondary : BColor.textPrimary)
                .frame(minHeight: 28, alignment: .leading)
            Spacer()
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(label(stage, transfer)))
        .accessibilityValue(Text(accessibilityState(mark)))
    }

    private func accessibilityState(_ mark: Mark) -> LocalizedStringKey {
        switch mark {
        case .done: "Done"
        case .active: "In progress"
        case .pending: "Waiting"
        case .failed: "Didn't go through"
        }
    }

    private func fill(_ mark: Mark) -> Color {
        switch mark {
        case .done, .active: BColor.accent
        case .failed: BColor.danger
        case .pending: .clear
        }
    }

    private func label(_ stage: Stage, _ transfer: Transfer) -> LocalizedStringKey {
        switch stage {
        case .safety: "Safety check"
        case .collecting: "Collecting your payment"
        case .sending: "Sending to \(transfer.recipientName)"
        case .delivered: "Delivered"
        }
    }
}
