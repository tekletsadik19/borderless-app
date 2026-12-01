import AppIntents
import BorderlessNetworking
import CoreSpotlight
import Foundation
import SwiftUI

/// A saved recipient as Siri, Spotlight and Shortcuts see them. Deliberately
/// leaves out the account number: names are what people say out loud.
struct RecipientEntity: AppEntity {
    static let typeDisplayRepresentation = TypeDisplayRepresentation(name: "Recipient")
    static let defaultQuery = RecipientQuery()

    let id: String
    let name: String
    let accountHolder: String
    let payoutMethod: String

    init(_ recipient: Recipient) {
        id = recipient.id
        name = recipient.displayName
        accountHolder = recipient.resolvedName
        payoutMethod = recipient.rail.displayName
    }

    var displayRepresentation: DisplayRepresentation {
        DisplayRepresentation(title: "\(name)", subtitle: "\(payoutMethod)")
    }
}

/// Resolves what the user said ("Mom") to a saved recipient. A string query
/// rather than only the index: the list is the server's, and can change
/// between launches.
struct RecipientQuery: EntityStringQuery {
    func entities(for identifiers: [String]) async throws -> [RecipientEntity] {
        await SiriBridge.shared.recipients().filter { identifiers.contains($0.id) }.map(RecipientEntity.init)
    }

    func entities(matching string: String) async throws -> [RecipientEntity] {
        let all = await SiriBridge.shared.recipients()
        let matches = all.filter { $0.displayName.localizedStandardContains(string) || $0.resolvedName.localizedStandardContains(string) }
        // Nothing matched ("Mum" for a saved "Mom"): offer everyone, so Siri
        // asks "which one?" instead of giving up.
        return (matches.isEmpty ? all : matches).map(RecipientEntity.init)
    }

    func suggestedEntities() async throws -> [RecipientEntity] {
        await SiriBridge.shared.recipients().map(RecipientEntity.init)
    }
}

extension View {
    /// Tells Siri which recipient is on screen, so "send them money" works
    /// while looking at one. One primary item per screen, so it is a user
    /// activity rather than a per-row annotation.
    @ViewBuilder
    func onscreenRecipient(_ id: String) -> some View {
        if #available(iOS 18.2, *) {
            userActivity("app.borderless.recipient") { activity in
                activity.appEntityIdentifier = EntityIdentifier(for: RecipientEntity.self, identifier: id)
            }
        } else {
            self
        }
    }
}

@available(iOS 18.0, *)
extension RecipientEntity: IndexedEntity {
    var attributeSet: CSSearchableItemAttributeSet {
        let set = CSSearchableItemAttributeSet(contentType: .content)
        set.displayName = name
        set.contentDescription = String(localized: "Send money to \(name) with \(payoutMethod)")
        set.keywords = [name, accountHolder]
        return set
    }
}
