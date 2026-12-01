import BorderlessAPI
import Connect
import Foundation

/// Talks to the real `recipients.v1.RecipientsService`: the sender's saved
/// recipients, kept on the server, and the name check against the payout
/// partner's records (simulated partners until one is signed).
///
/// The server normalizes account numbers (`+251 911…`, `0911…` and `911…` are
/// one recipient) and checks the confirmed name again when a recipient is
/// added, so `add` can fail with `.nameMismatch` even after `checkName`.
///
/// Every call carries the signed-in user's bearer token; the service checks it
/// with identity-auth and only ever shows this user's recipients.
public actor RealRecipientsClient: RecipientsClient {
    private nonisolated let client: any Borderless_Recipients_V1_RecipientsServiceClientInterface
    private nonisolated let token: (@Sendable () async throws -> String)?

    public init(client: Connect.ProtocolClientInterface, token: (@Sendable () async throws -> String)? = nil) {
        self.client = Borderless_Recipients_V1_RecipientsServiceClient(client: client)
        self.token = token
    }

    /// For tests: any implementation of the generated client interface.
    public init(interface: any Borderless_Recipients_V1_RecipientsServiceClientInterface, token: (@Sendable () async throws -> String)? = nil) {
        self.client = interface
        self.token = token
    }

    private nonisolated func headers() async throws -> Connect.Headers {
        guard let token else { return [:] }
        do { return ["Authorization": ["Bearer \(try await token())"]] } catch { throw RecipientError.network }
    }

    // MARK: RecipientsClient

    public func list() async throws -> [Recipient] {
        let response = try Self.unwrap(await client.listRecipients(request: Borderless_Recipients_V1_ListRecipientsRequest(), headers: try await headers()))
        return response.recipients.compactMap(Self.recipient)
    }

    public func checkName(rail: PayoutRail, accountReference: String) async throws -> String? {
        var request = Borderless_Recipients_V1_CheckRecipientNameRequest()
        request.rail = Self.proto(rail)
        request.accountReference = accountReference
        let response = try Self.unwrap(await client.checkRecipientName(request: request, headers: try await headers()))
        return response.found ? response.resolvedName : nil
    }

    public func add(rail: PayoutRail, accountReference: String, displayName: String, confirmedResolvedName: String) async throws -> Recipient {
        var request = Borderless_Recipients_V1_AddRecipientRequest()
        request.rail = Self.proto(rail)
        request.accountReference = accountReference
        request.displayName = displayName
        request.confirmedResolvedName = confirmedResolvedName
        let response = try Self.unwrap(await client.addRecipient(request: request, headers: try await headers()))
        // The server stores its normalized account and the partner's spelling
        // of the name, so read the saved recipient back rather than echoing input.
        if let saved = try await list().first(where: { $0.id == response.recipientID }) { return saved }
        return Recipient(id: response.recipientID, rail: rail, accountReference: accountReference, displayName: displayName, resolvedName: confirmedResolvedName)
    }

    public func rename(id: String, displayName: String) async throws -> Recipient {
        var request = Borderless_Recipients_V1_RenameRecipientRequest()
        request.recipientID = id
        request.displayName = displayName
        let response = try Self.unwrap(await client.renameRecipient(request: request, headers: try await headers()))
        guard let recipient = Self.recipient(response.recipient) else { throw RecipientError.network }
        return recipient
    }

    public func remove(id: String) async throws {
        var request = Borderless_Recipients_V1_RemoveRecipientRequest()
        request.recipientID = id
        _ = try Self.unwrap(await client.removeRecipient(request: request, headers: try await headers()))
    }

    // MARK: Mapping

    static func proto(_ rail: PayoutRail) -> Borderless_Recipients_V1_PayoutRail {
        switch rail {
        case .telebirr: .telebirr
        case .mpesa: .mpesa
        case .kacha: .kacha
        case .yaya: .yaya
        case .bank: .bank
        case .cbeBirr: .cbeBirr
        case .cashPickup: .cashPickup
        }
    }

    static func rail(_ proto: Borderless_Recipients_V1_PayoutRail) -> PayoutRail? {
        switch proto {
        case .telebirr: .telebirr
        case .mpesa: .mpesa
        case .kacha: .kacha
        case .yaya: .yaya
        case .bank: .bank
        case .cbeBirr: .cbeBirr
        case .cashPickup: .cashPickup
        default: nil
        }
    }

    static func recipient(_ value: Borderless_Recipients_V1_Recipient) -> Recipient? {
        guard let rail = rail(value.rail) else { return nil }
        return Recipient(id: value.recipientID, rail: rail, accountReference: value.accountReference,
                         displayName: value.displayName, resolvedName: value.resolvedName)
    }

    /// Maps the server's status codes to what the add/edit screens show.
    static func unwrap<T>(_ response: ResponseMessage<T>) throws -> T {
        if let message = response.message { return message }
        switch response.error?.code {
        case .failedPrecondition: throw RecipientError.nameMismatch
        case .alreadyExists: throw RecipientError.duplicate
        case .notFound: throw RecipientError.notFound
        default: throw RecipientError.network
        }
    }
}
