//
//  ReviewSession+Together.swift
//  ReviewCore
//
//  Feeds study groups: each answer becomes a small event (note GUID, rating,
//  new interval) in the Together outbox. Never blocks or fails a review; the
//  recorder is a no-op in tests and when nobody is signed in to Together.
//

import AnkiClients
import AnkiKit
import AnkiServices
import Dependencies
import Foundation
import TogetherKit

extension ReviewSession {
    /// Call after the engine accepted an answer. `card` is the record as it was
    /// queued (before the answer), so its queue/type say what kind of review it was.
    func recordTogetherAnswer(card: CardRecord, noteGUID: String?, rating: Rating, timeSpentMs: UInt32, answeredAt: Date) {
        @Dependency(\.togetherRecorder) var together
        guard together.isLive, TogetherSettings.isSignedIn, let noteGUID, !noteGUID.isEmpty else { return }
        @Dependency(\.cardClient) var cards
        let kind = ReviewEvent.kind(queue: card.queue, type: card.type)
        // Resolve the dependencies here: a detached task captures the wrappers'
        // mutable storage and does not inherit the caller's dependency context.
        let recorder = together, cardClient = cards
        Task.detached(priority: .utility) {
            // The interval after the answer: read the card back. Learning steps report 0.
            var interval = 0
            if let after = try? await cardClient.fetchByNote(card.nid).first(where: { $0.id == card.id }),
               after.type == 2 /* review */ {
                interval = max(Int(after.ivl), 0)
            }
            await recorder.answered(ReviewEvent(
                reviewedAt: answeredAt,
                localDay: TogetherSettings.studyDay(for: answeredAt),
                noteGuid: noteGUID,
                cardOrd: Int(card.ord),
                deckId: card.did.rawValue,
                rating: Int(rating.rawValue),
                kind: kind,
                durationMs: Int(timeSpentMs),
                intervalDays: interval
            ))
        }
    }

    func recordTogetherUndo() {
        @Dependency(\.togetherRecorder) var together
        guard together.isLive else { return }
        let recorder = together
        Task.detached(priority: .utility) { await recorder.undid() }
    }

    /// When a session ends: upload, with how much is still due across the collection.
    func flushTogether() {
        @Dependency(\.togetherRecorder) var together
        guard together.isLive, TogetherSettings.isSignedIn else { return }
        @Dependency(\.decksService) var decks
        let recorder = together, deckService = decks
        Task.detached(priority: .utility) {
            let remaining = (try? deckService.fetchTree())?.reduce(0) { $0 + $1.counts.learnCount + $1.counts.reviewCount }
            await recorder.flush(remaining)
        }
    }
}
