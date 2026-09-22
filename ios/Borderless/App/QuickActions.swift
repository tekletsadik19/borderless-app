import UIKit

/// Actions offered from a long-press on the app icon on the Home Screen —
/// the fastest possible path in, since it skips opening the app first.
enum HomeQuickAction: String {
    case send = "app.borderless.quickaction.send"
    case addMoney = "app.borderless.quickaction.addMoney"
}

/// A small app delegate whose only job is quick actions: SwiftUI's `App`
/// has no hook for `UIApplicationShortcutItem`, so this is the minimum
/// UIKit surface needed. Everything else stays in `BorderlessApp`.
final class QuickActionAppDelegate: NSObject, UIApplicationDelegate {
    /// Set by `BorderlessApp` once the SwiftUI state is ready to receive one.
    var onQuickAction: ((HomeQuickAction) -> Void)?
    /// Caught before `onQuickAction` is wired up, for a cold launch from the icon.
    private(set) var launchQuickAction: HomeQuickAction?

    func application(_ application: UIApplication, didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]? = nil) -> Bool {
        application.shortcutItems = [
            UIApplicationShortcutItem(
                type: HomeQuickAction.send.rawValue,
                localizedTitle: String(localized: "Send money"),
                localizedSubtitle: nil,
                icon: UIApplicationShortcutIcon(systemImageName: "paperplane.fill")
            ),
            UIApplicationShortcutItem(
                type: HomeQuickAction.addMoney.rawValue,
                localizedTitle: String(localized: "Add money"),
                localizedSubtitle: nil,
                icon: UIApplicationShortcutIcon(systemImageName: "plus.circle.fill")
            ),
        ]
        if let item = launchOptions?[.shortcutItem] as? UIApplicationShortcutItem, let action = HomeQuickAction(rawValue: item.type) {
            launchQuickAction = action
        }
        return true
    }

    /// The app was already running or backgrounded: fires immediately.
    func application(_ application: UIApplication, performActionFor shortcutItem: UIApplicationShortcutItem, completionHandler: @escaping (Bool) -> Void) {
        if let action = HomeQuickAction(rawValue: shortcutItem.type) { onQuickAction?(action) }
        completionHandler(true)
    }
}
