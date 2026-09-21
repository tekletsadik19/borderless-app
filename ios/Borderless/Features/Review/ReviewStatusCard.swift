import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// What a sender sees when a transfer is being checked: what is happening,
/// what we need from them (if anything), how long it takes, that their money
/// is safe, and a person to talk to. Never why: see `TransferReview`.
struct ReviewStatusCard: View {
    let review: TransferReview
    let onAnswer: () -> Void
    let onTalk: () -> Void
    @Environment(\.locale) private var locale

    var body: some View {
        VStack(alignment: .leading, spacing: BSpacing.sm) {
            HStack(alignment: .top, spacing: BSpacing.sm) {
                Ph(icon, .fill, size: 24).foregroundStyle(review.needsSender ? BColor.gold : BColor.accent)
                    .frame(width: 32, height: 32)
                    .accessibilityHidden(true)
                VStack(alignment: .leading, spacing: BSpacing.xxs) {
                    title.bFont(.headline).foregroundStyle(BColor.textPrimary)
                    detail.bFont(.callout).foregroundStyle(BColor.textSecondary).fixedSize(horizontal: false, vertical: true)
                }
            }
            VStack(alignment: .leading, spacing: BSpacing.xxs) {
                Text(verbatim: ReviewPresentation.timeline(for: review, locale: locale)).bFont(.callout).foregroundStyle(BColor.textPrimary)
                    .fixedSize(horizontal: false, vertical: true)
                Text(verbatim: ReviewPresentation.updated(review, locale: locale)).bFont(.caption).foregroundStyle(BColor.textSecondary)
            }
            if review.needsSender {
                PrimaryButton("Answer now", action: onAnswer)
            }
            HStack(alignment: .top, spacing: BSpacing.xs) {
                Ph(.shieldCheck, .fill, size: 16).foregroundStyle(BColor.success)
                Text("Your money is safe. If we can't complete this transfer, you get all of it back.")
                    .bFont(.caption).foregroundStyle(BColor.textSecondary).fixedSize(horizontal: false, vertical: true)
            }
            PrimaryButton("Talk to a person", style: .outline, action: onTalk)
        }
        .padding(BSpacing.md)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
        .overlay(RoundedRectangle(cornerRadius: BRadius.md).strokeBorder(review.needsSender ? BColor.gold.opacity(0.7) : .clear, lineWidth: 1.5))
        .accessibilityElement(children: .contain)
    }

    private var icon: PhIcon {
        switch review.stage {
        case .checking: .shieldCheck
        case .needsInformation: .warningCircle
        case .reviewing: .clock
        }
    }

    private var title: Text {
        switch review.stage {
        case .checking: Text("We're running a routine safety check")
        case .needsInformation: Text("We need one thing from you")
        case .reviewing: Text("Thanks. We're looking at it")
        }
    }

    private var detail: Text {
        switch review.stage {
        case .checking: Text("This is standard for transfers like yours. You don't need to do anything.")
        case .needsInformation(.sourceOfFunds): Text("Tell us where this money comes from. We ask everyone sending a larger amount, and it lets us continue.")
        case .reviewing: Text("A member of our team is checking your answer. You don't need to do anything else. We'll update you here.")
        }
    }
}

/// The one question we ask on a larger transfer. Plain options, an optional note.
struct SourceOfFundsSheet: View {
    let onSubmit: (ReviewResponse) async -> Bool
    @Environment(\.dismiss) private var dismiss
    @State private var choice: SourceOfFunds?
    @State private var note = ""
    @State private var isSending = false
    @State private var failed = false

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Button { dismiss() } label: {
                    Ph(.x, .bold, size: 20).foregroundStyle(BColor.textPrimary).frame(width: 44, height: 44).contentShape(Rectangle())
                }
                .accessibilityLabel(Text("Close"))
                Spacer()
            }
            .padding(.leading, ScreenScaffold<EmptyView, EmptyView>.horizontalMargin - 16)
            .frame(height: BSize.topBar)
            ScreenScaffold(title: "Where does this money come from?", subtitle: "A standard question for larger transfers. Your answer stays private.") {
                ScrollView {
                    VStack(alignment: .leading, spacing: BSpacing.xs) {
                        ForEach(SourceOfFunds.allCases) { option in row(option) }
                        VStack(alignment: .leading, spacing: BSpacing.xs) {
                            Text("Anything else we should know? (optional)").bFont(.callout).foregroundStyle(BColor.textSecondary)
                            TextField("Add a short note", text: $note, axis: .vertical)
                                .lineLimit(2...4)
                                .bFont(.body)
                                .padding(BSpacing.md)
                                .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
                                .onChange(of: note) { _, value in
                                    if value.count > ReviewResponse.maximumNoteLength { note = String(value.prefix(ReviewResponse.maximumNoteLength)) }
                                }
                        }
                        .padding(.top, BSpacing.sm)
                        if failed {
                            Text("That didn't go through. Check your connection and try again.").bFont(.callout).foregroundStyle(BColor.danger)
                        }
                    }
                }
                .scrollDismissesKeyboard(.interactively)
            } footer: {
                PrimaryButton("Send answer", isLoading: isSending) { submit() }
                    .disabled(choice == nil)
            }
        }
        .background(BColor.background.ignoresSafeArea())
    }

    private func row(_ option: SourceOfFunds) -> some View {
        let selected = choice == option
        return Button { choice = option } label: {
            HStack {
                option.title.bFont(.headline).foregroundStyle(BColor.textPrimary)
                Spacer(minLength: BSpacing.sm)
                SelectionMark(selected: selected)
            }
            .padding(.horizontal, BSpacing.md)
            .frame(maxWidth: .infinity, minHeight: 52)
            .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            .overlay(RoundedRectangle(cornerRadius: BRadius.md).strokeBorder(selected ? BColor.accent : .clear, lineWidth: 1.5))
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }

    private func submit() {
        guard let choice else { return }
        isSending = true
        failed = false
        Task {
            let ok = await onSubmit(ReviewResponse(sourceOfFunds: choice, note: note))
            isSending = false
            if ok { dismiss() } else { failed = true }
        }
    }
}

extension SourceOfFunds {
    var title: Text {
        switch self {
        case .salary: Text("Salary or wages")
        case .savings: Text("Savings")
        case .business: Text("Business income")
        case .gift: Text("A gift or family support")
        case .propertySale: Text("Sale of property or assets")
        case .other: Text("Something else")
        }
    }
}
