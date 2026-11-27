//
//  TogetherRecorder.swift
//  TogetherKit
//
//  The one seam the study screen calls. Live: the persistent outbox. Tests and
//  previews: no-ops, so no review test ever touches the network.
//

package import Dependencies
package import Foundation

package struct TogetherRecorder: Sendable {
    /// False in tests and previews: callers skip any work done only to build events.
    package var isLive: Bool
    /// One answer, right after the engine accepted it.
    package var answered: @Sendable (_ event: ReviewEvent) async -> Void
    /// The last answer was undone.
    package var undid: @Sendable () async -> Void
    /// Upload what's waiting; pass today's remaining due (reviews + learning) when known.
    package var flush: @Sendable (_ remainingDue: Int?) async -> Void
}

extension TogetherRecorder: DependencyKey {
    package static let liveValue = TogetherRecorder(
        isLive: true,
        answered: { await ReviewOutbox.shared.record($0) },
        undid: { await ReviewOutbox.shared.undoLast() },
        flush: { await ReviewOutbox.shared.flush(remainingDue: $0) }
    )

    package static let testValue = TogetherRecorder(isLive: false, answered: { _ in }, undid: {}, flush: { _ in })
    package static let previewValue = testValue
}

extension DependencyValues {
    package var togetherRecorder: TogetherRecorder {
        get { self[TogetherRecorder.self] }
        set { self[TogetherRecorder.self] = newValue }
    }
}

extension ReviewEvent {
    /// Maps Anki's card queue (before the answer) to the server's kind.
    /// queue: 0 new, 1 learning, 2 review, 3 day-learning (relearning/learning
    /// across days), 4 preview; type 3 = relearning.
    package static func kind(queue: Int16, type: Int16) -> String {
        switch queue {
        case 0: "new"
        case 2: "review"
        case 1, 3: type == 3 ? "relearning" : "learning"
        default: type == 2 ? "review" : (type == 0 ? "new" : "learning")
        }
    }
}
