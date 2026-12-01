import SwiftUI
import WidgetKit

@main
struct BorderlessWidgetsBundle: WidgetBundle {
    var body: some Widget {
        TransferLiveActivity()
        RateWidget()
        if #available(iOS 18.0, *) {
            SendMoneyControl()
            AddMoneyControl()
        }
    }
}
