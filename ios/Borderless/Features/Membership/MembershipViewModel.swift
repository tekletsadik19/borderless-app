import BorderlessNetworking
import Foundation
import Observation

@MainActor
@Observable
final class MembershipViewModel {
    private(set) var membership: Membership?
    private(set) var isLoading = false
    private(set) var failure = false

    private let client: any MembershipClient
    /// Notified whenever the tier actually changes, so a host screen (the
    /// Settings row) can refresh without re-fetching itself.
    var onChange: (MembershipTier) -> Void = { _ in }

    init(client: any MembershipClient) {
        self.client = client
    }

    func load() async {
        isLoading = true
        failure = false
        do {
            membership = try await client.current()
        } catch {
            failure = true
        }
        isLoading = false
    }

    func upgrade() async {
        isLoading = true
        failure = false
        do {
            let updated = try await client.upgrade()
            membership = updated
            onChange(updated.tier)
        } catch {
            failure = true
        }
        isLoading = false
    }

    func cancel() async {
        isLoading = true
        failure = false
        do {
            let updated = try await client.cancel()
            membership = updated
            onChange(updated.tier)
        } catch {
            failure = true
        }
        isLoading = false
    }
}
