import BorderlessNetworking
import Foundation
import Observation

/// Adding a saved recipient from the Recipients tab: pick a rail, type the
/// account number, see the name the payout network has on file, then give
/// them a name you recognise. Nothing can be saved until the name is confirmed.
@MainActor
@Observable
final class RecipientEditorModel {
    enum NameCheck: Equatable { case idle, checking, found(String), notFound, failed }
    enum Failure: Equatable { case network, nameChanged, duplicate(String) }

    static let minimumDigits = 9
    static let maximumDigits = 15
    static let maximumNameLength = 40

    private let client: any RecipientsClient
    private let existing: [Recipient]
    private var checkTask: Task<Void, Never>?

    private(set) var rail: PayoutRail = .telebirr
    private(set) var reference = ""
    private(set) var nameCheck: NameCheck = .idle
    private(set) var isSaving = false
    private(set) var failure: Failure?
    var displayName = "" {
        didSet { if displayName.count > Self.maximumNameLength { displayName = String(displayName.prefix(Self.maximumNameLength)) } }
    }

    init(client: any RecipientsClient, existing: [Recipient]) {
        self.client = client
        self.existing = existing
    }

    var resolvedName: String? {
        if case .found(let name) = nameCheck { name } else { nil }
    }

    var trimmedName: String { displayName.trimmingCharacters(in: .whitespaces) }
    var canSave: Bool { resolvedName != nil && !trimmedName.isEmpty && failure == nil && !isSaving }

    func selectRail(_ new: PayoutRail) {
        guard new != rail else { return }
        rail = new
        recheck()
    }

    func setReference(_ raw: String) {
        let digits = String(raw.filter { $0.isASCII && $0.isNumber }.prefix(Self.maximumDigits))
        guard digits != reference else { return }
        reference = digits
        recheck()
    }

    /// Runs the network name check for the current rail and number. A slow
    /// answer for a number that has since changed is ignored.
    private func recheck() {
        checkTask?.cancel()
        failure = nil
        nameCheck = .idle
        guard reference.count >= Self.minimumDigits else { return }
        if let saved = existing.first(where: { $0.rail == rail && $0.accountReference == reference }) {
            failure = .duplicate(saved.displayName)
            return
        }
        nameCheck = .checking
        let checkedRail = rail, checkedReference = reference
        checkTask = Task { [client] in
            let result: NameCheck
            do {
                result = try await client.checkName(rail: checkedRail, accountReference: checkedReference).map(NameCheck.found) ?? .notFound
            } catch {
                result = .failed
            }
            guard !Task.isCancelled, self.rail == checkedRail, self.reference == checkedReference else { return }
            nameCheck = result
        }
    }

    /// Waits for an in-flight name check. For tests and for Save right after typing.
    func settle() async { await checkTask?.value }

    func save() async -> Recipient? {
        guard canSave, let resolved = resolvedName else { return nil }
        isSaving = true
        failure = nil
        defer { isSaving = false }
        do {
            return try await client.add(rail: rail, accountReference: reference, displayName: trimmedName, confirmedResolvedName: resolved)
        } catch RecipientError.nameMismatch {
            failure = .nameChanged
        } catch RecipientError.duplicate {
            failure = .duplicate(existing.first { $0.rail == rail && $0.accountReference == reference }?.displayName ?? trimmedName)
        } catch {
            failure = .network
        }
        return nil
    }
}

/// What the sender has done with one saved person, from their transfer history.
/// Transfers only carry the name the sender used, so this matches on that.
struct RecipientStats: Equatable {
    let completedCount: Int
    let last: Transfer?

    static func summarize(_ recipient: Recipient, in transfers: [Transfer]) -> RecipientStats {
        let mine = transfers.filter { $0.recipientName == recipient.displayName }
        return RecipientStats(
            completedCount: mine.filter { $0.status == .completed }.count,
            last: mine.max { $0.createdAt < $1.createdAt }
        )
    }
}
