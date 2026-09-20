import AuthenticationServices
import CryptoKit
import Foundation
import UIKit

struct AppleCredential: Equatable, Sendable {
    let identityToken: String
    /// The raw nonce; Apple was given its SHA-256.
    let nonce: String
}

enum AppleAuthError: Error { case cancelled, failed }

/// Runs the Sign in with Apple sheet. Behind a protocol so tests and UI
/// tests never show a system sheet.
protocol AppleAuthorizer: Sendable {
    @MainActor func authorize() async throws -> AppleCredential
}

struct FakeAppleAuthorizer: AppleAuthorizer {
    func authorize() async throws -> AppleCredential { AppleCredential(identityToken: "uitest-apple-user", nonce: "uitest-nonce") }
}

@MainActor
final class SystemAppleAuthorizer: NSObject, AppleAuthorizer, ASAuthorizationControllerDelegate, ASAuthorizationControllerPresentationContextProviding {
    private var continuation: CheckedContinuation<AppleCredential, Error>?
    private var rawNonce = ""

    func authorize() async throws -> AppleCredential {
        rawNonce = Self.randomNonce()
        let request = ASAuthorizationAppleIDProvider().createRequest()
        request.requestedScopes = [] // we need identity only, not name or email
        request.nonce = Self.sha256Hex(rawNonce)
        let controller = ASAuthorizationController(authorizationRequests: [request])
        controller.delegate = self
        controller.presentationContextProvider = self
        return try await withCheckedThrowingContinuation { continuation in
            self.continuation = continuation
            controller.performRequests()
        }
    }

    func authorizationController(controller: ASAuthorizationController, didCompleteWithAuthorization authorization: ASAuthorization) {
        guard let credential = authorization.credential as? ASAuthorizationAppleIDCredential,
              let data = credential.identityToken, let token = String(data: data, encoding: .utf8)
        else { return finish(.failure(AppleAuthError.failed)) }
        finish(.success(AppleCredential(identityToken: token, nonce: rawNonce)))
    }

    func authorizationController(controller: ASAuthorizationController, didCompleteWithError error: Error) {
        let cancelled = (error as? ASAuthorizationError)?.code == .canceled
        finish(.failure(cancelled ? AppleAuthError.cancelled : AppleAuthError.failed))
    }

    func presentationAnchor(for controller: ASAuthorizationController) -> ASPresentationAnchor {
        UIApplication.shared.connectedScenes.compactMap { ($0 as? UIWindowScene)?.keyWindow }.first ?? ASPresentationAnchor()
    }

    private func finish(_ result: Result<AppleCredential, Error>) {
        continuation?.resume(with: result)
        continuation = nil
    }

    static func randomNonce(length: Int = 32) -> String {
        var bytes = [UInt8](repeating: 0, count: length)
        precondition(SecRandomCopyBytes(kSecRandomDefault, length, &bytes) == errSecSuccess)
        return bytes.map { String(format: "%02x", $0) }.joined()
    }

    static func sha256Hex(_ value: String) -> String {
        SHA256.hash(data: Data(value.utf8)).map { String(format: "%02x", $0) }.joined()
    }
}
