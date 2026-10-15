import BorderlessNetworking
import BorderlessUI
import SwiftUI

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
