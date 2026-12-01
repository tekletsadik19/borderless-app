import BorderlessAPI
import Connect
import XCTest
@testable import BorderlessNetworking

final class RealRecipientsClientTests: XCTestCase {
    /// A canned service: returns what it is told, records requests and headers.
    private final class FakeService: Borderless_Recipients_V1_RecipientsServiceClientInterface, @unchecked Sendable {
        var list = Borderless_Recipients_V1_ListRecipientsResponse()
        var check = Borderless_Recipients_V1_CheckRecipientNameResponse()
        var add = Borderless_Recipients_V1_AddRecipientResponse()
        var rename = Borderless_Recipients_V1_RenameRecipientResponse()
        var error: ConnectError?
        private(set) var lastAdd: Borderless_Recipients_V1_AddRecipientRequest?
        private(set) var lastCheck: Borderless_Recipients_V1_CheckRecipientNameRequest?
        private(set) var lastRemove: Borderless_Recipients_V1_RemoveRecipientRequest?
        private(set) var lastHeaders: Connect.Headers = [:]

        private func reply<T: ProtobufMessage>(_ message: T, _ headers: Connect.Headers) -> ResponseMessage<T> {
            lastHeaders = headers
            if let error { return ResponseMessage(code: error.code, result: .failure(error)) }
            return ResponseMessage(result: .success(message))
        }

        func addRecipient(request: Borderless_Recipients_V1_AddRecipientRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Recipients_V1_AddRecipientResponse> { lastAdd = request; return reply(add, headers) }
        func checkRecipientName(request: Borderless_Recipients_V1_CheckRecipientNameRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Recipients_V1_CheckRecipientNameResponse> { lastCheck = request; return reply(check, headers) }
        func listRecipients(request: Borderless_Recipients_V1_ListRecipientsRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Recipients_V1_ListRecipientsResponse> { reply(list, headers) }
        func getRecipient(request: Borderless_Recipients_V1_GetRecipientRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Recipients_V1_GetRecipientResponse> { reply(.init(), headers) }
        func renameRecipient(request: Borderless_Recipients_V1_RenameRecipientRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Recipients_V1_RenameRecipientResponse> { reply(rename, headers) }
        func removeRecipient(request: Borderless_Recipients_V1_RemoveRecipientRequest, headers: Connect.Headers) async -> ResponseMessage<Borderless_Recipients_V1_RemoveRecipientResponse> { lastRemove = request; return reply(.init(), headers) }
    }

    private func proto(id: String, rail: Borderless_Recipients_V1_PayoutRail, ref: String, display: String, name: String) -> Borderless_Recipients_V1_Recipient {
        var r = Borderless_Recipients_V1_Recipient()
        r.recipientID = id; r.rail = rail; r.accountReference = ref; r.displayName = display; r.resolvedName = name
        return r
    }

    func testListMapsRailsAndDropsUnknownOnes() async throws {
        let service = FakeService()
        service.list.recipients = [
            proto(id: "a", rail: .telebirr, ref: "911223344", display: "Mom", name: "Tigist Alemu"),
            proto(id: "b", rail: .cashPickup, ref: "adama", display: "Aunt", name: "Almaz Tadesse"),
            proto(id: "c", rail: .unspecified, ref: "x", display: "?", name: "?"),
        ]
        let list = try await RealRecipientsClient(interface: service, token: { "tok" }).list()
        XCTAssertEqual(list.map(\.id), ["a", "b"])
        XCTAssertEqual(list[1].rail, .cashPickup)
        XCTAssertEqual(service.lastHeaders["Authorization"], ["Bearer tok"])
    }

    func testCheckNameReturnsNilForAnUnknownAccount() async throws {
        let service = FakeService()
        service.check.found = false
        let client = RealRecipientsClient(interface: service)
        let name = try await client.checkName(rail: .mpesa, accountReference: "700556600")
        XCTAssertNil(name)
        XCTAssertEqual(service.lastCheck?.rail, .mpesa)

        service.check.found = true
        service.check.resolvedName = "Dawit Bekele"
        let found = try await client.checkName(rail: .mpesa, accountReference: "700556677")
        XCTAssertEqual(found, "Dawit Bekele")
    }

    func testAddReturnsTheServersNormalizedRecipient() async throws {
        let service = FakeService()
        service.add.recipientID = "new"
        service.list.recipients = [proto(id: "new", rail: .telebirr, ref: "911223344", display: "Mom", name: "Tigist Alemu")]
        let saved = try await RealRecipientsClient(interface: service).add(rail: .telebirr, accountReference: "+251 911 22 33 44", displayName: "Mom", confirmedResolvedName: "tigist alemu")
        XCTAssertEqual(saved, Recipient(id: "new", rail: .telebirr, accountReference: "911223344", displayName: "Mom", resolvedName: "Tigist Alemu"))
        XCTAssertEqual(service.lastAdd?.confirmedResolvedName, "tigist alemu")
    }

    func testServerErrorsMapToRecipientErrors() async {
        let cases: [(Code, RecipientError)] = [(.failedPrecondition, .nameMismatch), (.alreadyExists, .duplicate), (.notFound, .notFound), (.unavailable, .network)]
        for (code, expected) in cases {
            let service = FakeService()
            service.error = ConnectError(code: code, message: "x", exception: nil, details: [], metadata: [:])
            do {
                _ = try await RealRecipientsClient(interface: service).add(rail: .telebirr, accountReference: "911223344", displayName: "Mom", confirmedResolvedName: "X")
                XCTFail("\(code): expected an error")
            } catch {
                XCTAssertEqual(error as? RecipientError, expected, "\(code)")
            }
        }
    }

    func testRemoveSendsTheID() async throws {
        let service = FakeService()
        try await RealRecipientsClient(interface: service).remove(id: "r1")
        XCTAssertEqual(service.lastRemove?.recipientID, "r1")
    }
}
