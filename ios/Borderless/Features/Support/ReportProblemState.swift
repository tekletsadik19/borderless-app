import BorderlessNetworking
import Foundation

struct ReportProblemState: Equatable {
    static let minLength = 20
    static let maxLength = 1000

    var category: ProblemCategory?
    var transferID: String?
    var description = ""
    var hasAttachment = false
    var isSubmitting = false
    var failed = false
    var reference: String?
    /// Fixed for the life of the form so retries reuse one case.
    let idempotencyKey: String

    init(transferID: String? = nil, idempotencyKey: String = UUID().uuidString) {
        self.transferID = transferID
        self.idempotencyKey = idempotencyKey
    }

    var trimmed: String { description.trimmingCharacters(in: .whitespacesAndNewlines) }
    var isDescriptionValid: Bool { (Self.minLength...Self.maxLength).contains(trimmed.count) }
    var canSubmit: Bool { category != nil && isDescriptionValid && !isSubmitting && reference == nil }

    var report: ProblemReport? {
        guard let category else { return nil }
        return ProblemReport(category: category, transferID: transferID, description: trimmed, hasAttachment: hasAttachment)
    }
}

enum ReportProblemAction: Equatable {
    case selectCategory(ProblemCategory)
    case selectTransfer(String?)
    case setDescription(String)
    case setAttachment(Bool)
    case submit
    case submitted(String)
    case submitFailed
}

extension ReportProblemState {
    static func reduce(_ state: ReportProblemState, _ action: ReportProblemAction) -> ReportProblemState {
        var s = state
        switch action {
        case .selectCategory(let c): s.category = c
        case .selectTransfer(let id): s.transferID = id
        case .setDescription(let text): s.description = String(text.prefix(maxLength))
        case .setAttachment(let on): s.hasAttachment = on
        case .submit:
            guard s.canSubmit else { return s }
            s.isSubmitting = true
            s.failed = false
        case .submitted(let ref):
            s.isSubmitting = false
            s.failed = false
            s.reference = s.reference ?? ref
        case .submitFailed:
            s.isSubmitting = false
            s.failed = true
        }
        return s
    }
}
