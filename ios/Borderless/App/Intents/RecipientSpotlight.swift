import AppIntents
import BorderlessNetworking
import CoreSpotlight
import Foundation

/// Keeps Spotlight's copy of the saved recipients, and the names Siri has
/// learned for the Send shortcut, in step with the app's list.
@MainActor
final class RecipientSpotlight {
    static let shared = RecipientSpotlight()

    /// Changes run one after another: a delete-then-index pair must not interleave with the next.
    private var pending: Task<Void, Never>?

    func update(_ recipients: [Recipient]) {
        enqueue {
            if #available(iOS 18.0, *) {
                let index = CSSearchableIndex.default()
                try? await index.deleteAppEntities(ofType: RecipientEntity.self)
                try? await index.indexAppEntities(recipients.map(RecipientEntity.init))
            }
            BorderlessShortcuts.updateAppShortcutParameters()
        }
    }

    /// Signing out must not leave anyone's contacts searchable.
    func clear() {
        update([])
    }

    private func enqueue(_ work: @escaping @MainActor () async -> Void) {
        let previous = pending
        pending = Task {
            await previous?.value
            await work()
        }
    }
}
