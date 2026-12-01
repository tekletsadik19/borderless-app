import Foundation

/// What a `borderless://` link asks for: the rate widget and Control Center
/// controls open Send or Add money, and the Live Activity opens a receipt.
enum DeepLink: Equatable {
    case send
    case addMoney
    case receipt(transferID: String)

    init?(_ url: URL) {
        guard url.scheme == "borderless", let host = url.host else { return nil }
        switch host {
        case "send": self = .send
        case "add-money": self = .addMoney
        case "receipt":
            let id = url.lastPathComponent
            guard !id.isEmpty, id != "/" else { return nil }
            self = .receipt(transferID: id)
        default: return nil
        }
    }
}
