import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// The Send flow, presented full screen from the Send tab or Home.
struct SendFlowView: View {
    let model: SendViewModel
    let onClose: () -> Void

    var body: some View {
        let state = model.state
        GeometryReader { proxy in
            content(state, wide: proxy.size.width >= SendLayout.twoPaneWidth)
        }
        .background(BColor.background.ignoresSafeArea())
        .animation(.easeInOut(duration: 0.2), value: state.step)
        .duoFrameForReview()
    }

    private func content(_ state: SendState, wide: Bool) -> some View {
        VStack(spacing: 0) {
            topBar(state)
            Group {
                switch state.step {
                case .amount where wide:
                    HStack(spacing: 0) {
                        RecipientSidebar(model: model).frame(maxWidth: .infinity)
                        Rectangle().fill(BColor.separator).frame(width: 1)
                        AmountView(model: model).frame(maxWidth: .infinity)
                    }
                case .amount: AmountView(model: model)
                case .recipients: RecipientsView(model: model)
                case .addRecipient: AddRecipientView(model: model)
                case .review: ReviewView(model: model)
                case .tracking: TrackerView(model: model, onDone: onClose)
                }
            }
        }
    }

    private func topBar(_ state: SendState) -> some View {
        HStack {
            Button {
                if state.step == .amount || state.step == .tracking { onClose() } else { model.send(.back) }
            } label: {
                Ph(state.step == .amount || state.step == .tracking ? .x : .caretLeft, .bold, size: 20)
                    .foregroundStyle(BColor.textPrimary)
                    .frame(width: 44, height: 44)
                    .contentShape(Rectangle())
            }
            .accessibilityLabel(Text(state.step == .amount || state.step == .tracking ? "Close" : "Back"))
            .padding(.leading, ScreenScaffold<EmptyView, EmptyView>.horizontalMargin - 16)
            Spacer()
            if let index = state.step.progressIndex {
                HStack(spacing: 4) {
                    ForEach(0..<3, id: \.self) { i in
                        Capsule().fill(i <= index ? BColor.accent : BColor.separator).frame(width: 28, height: 4)
                    }
                }
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(Text("Step \(index + 1) of 3"))
                .padding(.trailing, ScreenScaffold<EmptyView, EmptyView>.horizontalMargin)
            }
        }
        .frame(height: BSize.topBar)
    }
}

extension SendState.Step {
    /// Position in the three-part flow: amount, recipient, review.
    var progressIndex: Int? {
        switch self {
        case .amount: 0
        case .recipients, .addRecipient: 1
        case .review: 2
        case .tracking: nil
        }
    }
}

extension SendState.Failure {
    var message: LocalizedStringKey {
        switch self {
        case .amountTooSmall: "The minimum is about €5, or the equivalent in this currency."
        case .quoteExpired: "The rate expired. We've updated it. Check the amount and continue."
        case .network: "Something went wrong. Check your connection and try again."
        case .nameNotFound: "We couldn't find that account. Check the number and try again."
        case .nameMismatch: "The name on the account changed. Check the details and try again."
        case .cancelTooLate: "It's too late to cancel. Your money is already on its way to them."
        }
    }
}

struct SendFailureBanner: View {
    let failure: SendState.Failure?

    var body: some View {
        if let failure {
            Text(failure.message)
                .bFont(.callout)
                .foregroundStyle(BColor.danger)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
                .accessibilityAddTraits(.updatesFrequently)
        }
    }
}
