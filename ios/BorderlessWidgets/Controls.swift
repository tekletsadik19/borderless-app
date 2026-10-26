import AppIntents
import SwiftUI
import WidgetKit

/// Control Center and Lock Screen buttons that open Send or Add money. They
/// only open the flow: the amount, Review and Face ID stay in the app, and an
/// iPhone that is locked asks for Face ID before the app opens.
@available(iOS 18.0, *)
struct SendMoneyControl: ControlWidget {
    static let kind = "app.borderless.control.send"

    var body: some ControlWidgetConfiguration {
        StaticControlConfiguration(kind: Self.kind) {
            ControlWidgetButton(action: OpenURLIntent(URL(string: "borderless://send")!)) {
                Label("Send money", systemImage: "paperplane.fill")
            }
        }
        .displayName("Send money")
        .description("Start a transfer.")
    }
}

@available(iOS 18.0, *)
struct AddMoneyControl: ControlWidget {
    static let kind = "app.borderless.control.addmoney"

    var body: some ControlWidgetConfiguration {
        StaticControlConfiguration(kind: Self.kind) {
            ControlWidgetButton(action: OpenURLIntent(URL(string: "borderless://add-money")!)) {
                Label("Add money", systemImage: "plus.circle.fill")
            }
        }
        .displayName("Add money")
        .description("Top up your balance.")
    }
}
