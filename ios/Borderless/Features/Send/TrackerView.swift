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

    private enum Stage: Int, CaseIterable { case safety, collecting, sending, delivered }
    private enum Mark { case done, active, pending, failed }

    var body: some View {
        let state = model.state
        if let transfer = state.transfer {
            ScreenScaffold(title: nil) {
                ScrollView {
                VStack(alignment: .leading, spacing: BSpacing.lg) {
                    header(transfer)
                    if transfer.status == .complianceReview, let review = transfer.review {
                        ReviewStatusCard(review: review, onAnswer: { answering = true }, onTalk: { showsChat = true })
                    }
                    VStack(alignment: .leading, spacing: 0) {
                        ForEach(Stage.allCases, id: \.self) { stage in
                            timelineRow(stage, mark: mark(stage, transfer.status), transfer: transfer, isLast: stage == .delivered)
                        }
                    }
                }
                }
                .scrollIndicators(.hidden)
            } footer: {
                VStack(spacing: BSpacing.xs) {
                    if state.failure == .cancelTooLate { SendFailureBanner(failure: state.failure) }
                    PrimaryButton("Done", style: transfer.status.isTerminal ? .primary : .secondary) { finish() }
                    if transfer.status.canCancel {
                        PrimaryButton("Cancel transfer", style: .outline, isLoading: state.isBusy) { confirmsCancel = true }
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
        VStack(alignment: .leading, spacing: BSpacing.md) {
            statusIcon(transfer.status)
            VStack(alignment: .leading, spacing: BSpacing.xs) {
                Text(headline(transfer)).bFont(.largeTitle).foregroundStyle(BColor.textPrimary)
                Text(detail(transfer)).bFont(.body).foregroundStyle(BColor.textSecondary)
            }
            .fixedSize(horizontal: false, vertical: true)
            .accessibilityElement(children: .combine)
            .accessibilityAddTraits(.updatesFrequently)
        }
    }

    @ViewBuilder
    private func statusIcon(_ status: TransferStatus) -> some View {
        let (icon, color): (PhIcon, Color) = switch status {
        case .completed: (.check, BColor.success)
        case .failed, .refunded, .cancelled: (.arrowUUpLeft, BColor.danger)
        default: (.paperPlaneTilt, BColor.accent)
        }
        Circle().fill(color.opacity(0.12)).frame(width: 72, height: 72)
            .overlay {
                if status.isTerminal {
                    Ph(icon, .bold, size: 30).foregroundStyle(color)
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

    // MARK: timeline

    private func mark(_ stage: Stage, _ status: TransferStatus) -> Mark {
        let active: Int? = switch status {
        case .quoteReserved: nil
        case .complianceReview: Stage.safety.rawValue
        case .payInPending: Stage.collecting.rawValue
        case .payInSettled, .payoutPending: Stage.sending.rawValue
        case .completed, .failed, .refunded, .cancelled: nil
        }
        switch status {
        case .completed: return .done
        case .failed, .refunded, .cancelled: return stage.rawValue < Stage.sending.rawValue ? .done : (stage == .sending ? .failed : .pending)
        default:
            guard let active else { return .pending }
            return stage.rawValue < active ? .done : (stage.rawValue == active ? .active : .pending)
        }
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
                }
            }
            Text(label(stage, transfer))
                .bFont(mark == .active ? .headline : .body)
                .foregroundStyle(mark == .pending ? BColor.textSecondary : BColor.textPrimary)
                .frame(minHeight: 28, alignment: .leading)
            Spacer()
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
