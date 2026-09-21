import BorderlessNetworking
import BorderlessUI
import SwiftUI

/// Two things every licensed transfer needs before the review: why it is
/// being sent, and where the money comes from. Kept to one short screen.
struct DetailsView: View {
    let model: SendViewModel
    @Environment(\.locale) private var locale

    var body: some View {
        let state = model.state
        ScreenScaffold(title: "A few details") {
            ScrollView {
                VStack(alignment: .leading, spacing: BSpacing.lg) {
                    purposeSection(state)
                    paySection(state)
                }
            }
            .scrollIndicators(.hidden)
        } footer: {
            PrimaryButton("Continue") { model.send(.continueFromDetails) }
                .disabled(state.purpose == nil || state.effectivePayIn == nil)
        }
    }

    // MARK: Purpose

    private func purposeSection(_ state: SendState) -> some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Text("What's this for?").bFont(.headline).foregroundStyle(BColor.textPrimary)
            Text("Every licensed provider has to ask. It helps keep transfers safe.")
                .bFont(.callout).foregroundStyle(BColor.textSecondary).fixedSize(horizontal: false, vertical: true)
            LazyVGrid(columns: [GridItem(.adaptive(minimum: 120), spacing: BSpacing.xs)], alignment: .leading, spacing: BSpacing.xs) {
                ForEach(TransferPurpose.allCases) { purpose in
                    let selected = state.purpose == purpose
                    Button { model.send(.purposeSelected(purpose)) } label: {
                        Text(purpose.title).bFont(.callout)
                            .foregroundStyle(selected ? BColor.onInk : BColor.textPrimary)
                            .lineLimit(1).minimumScaleFactor(0.8)
                            .frame(maxWidth: .infinity, minHeight: 44)
                            .background(selected ? BColor.ink : BColor.surface, in: Capsule())
                    }
                    .buttonStyle(.plain)
                    .accessibilityAddTraits(selected ? .isSelected : [])
                }
            }
        }
    }

    // MARK: Pay with

    private func paySection(_ state: SendState) -> some View {
        VStack(alignment: .leading, spacing: BSpacing.xs) {
            Text("How do you want to pay?").bFont(.headline).foregroundStyle(BColor.textPrimary)
            ForEach(state.availablePayIns) { method in
                payRow(method, state: state)
            }
        }
    }

    private func payRow(_ method: PayInMethod, state: SendState) -> some View {
        let selected = state.effectivePayIn == method
        let send = (state.lockedQuote ?? state.quote)?.send
        return Button { model.send(.payInSelected(method)) } label: {
            HStack(spacing: BSpacing.sm) {
                Ph(method.icon, .fill, size: 22)
                    .foregroundStyle(selected ? BColor.onInk : BColor.accent)
                    .frame(width: 40, height: 40)
                    .background(selected ? BColor.ink : BColor.background, in: Circle())
                VStack(alignment: .leading, spacing: BSpacing.xxs) {
                    Text(method.title(currency: state.currency)).bFont(.headline).foregroundStyle(BColor.textPrimary)
                    Text(detail(method, state: state, send: send)).bFont(.caption).foregroundStyle(BColor.textSecondary)
                }
                Spacer(minLength: 0)
                SelectionMark(selected: selected)
            }
            .padding(BSpacing.sm)
            .frame(maxWidth: .infinity, minHeight: 56)
            .background(BColor.surface, in: RoundedRectangle(cornerRadius: BRadius.md))
            .overlay(RoundedRectangle(cornerRadius: BRadius.md).strokeBorder(selected ? BColor.accent : .clear, lineWidth: 1.5))
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }

    private func detail(_ method: PayInMethod, state: SendState, send: Money?) -> String {
        switch method {
        case .wallet:
            return String(localized: "\(state.currency.money(state.balances.balance(in: state.currency)).formatted(in: locale)) available · Free · instant", locale: locale)
        case .bank:
            return String(localized: "Free · usually within seconds", locale: locale)
        case .card:
            let fee = send.map { method.fee(on: $0).formatted(in: locale) } ?? "1%"
            return String(localized: "\(fee) card fee · instant", locale: locale)
        }
    }
}

extension TransferPurpose {
    var title: LocalizedStringKey {
        switch self {
        case .family: "Family support"
        case .education: "School fees"
        case .medical: "Medical"
        case .housing: "Housing"
        case .gift: "A gift"
        case .savings: "Savings"
        case .business: "Business"
        case .other: "Something else"
        }
    }
}

extension PayInMethod {
    var icon: PhIcon {
        switch self {
        case .wallet: .lock
        case .bank: .shieldCheck
        case .card: .creditCard
        }
    }

    func title(currency: Currency) -> LocalizedStringKey {
        switch self {
        case .wallet: "\(currency.code) balance"
        case .bank: "Bank transfer (SEPA Instant)"
        case .card: "Debit or credit card"
        }
    }

    var summaryTitle: LocalizedStringKey {
        switch self {
        case .wallet: "Your balance"
        case .bank: "Bank transfer"
        case .card: "Card"
        }
    }
}

/// A filled check when chosen, an empty ring when not. Clearer than a "+".
struct SelectionMark: View {
    let selected: Bool
    var size: CGFloat = 22

    var body: some View {
        Group {
            if selected {
                Ph(.checkCircle, .fill, size: size).foregroundStyle(BColor.accent)
            } else {
                Circle().strokeBorder(BColor.textSecondary.opacity(0.5), lineWidth: 1.5).frame(width: size - 2, height: size - 2)
                    .frame(width: size, height: size)
            }
        }
        .accessibilityHidden(true)
    }
}
