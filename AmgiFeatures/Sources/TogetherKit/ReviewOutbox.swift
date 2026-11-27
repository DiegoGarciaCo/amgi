//
//  ReviewOutbox.swift
//  TogetherKit
//
//  Answers are recorded locally first and uploaded in batches, so studying
//  offline (or with the home server down) loses nothing. The server dedupes by
//  event id, so re-sending after a timeout is safe.
//

package import Foundation
import OSLog

private let log = Logger(subsystem: "com.diegogarciaco.together", category: "outbox")

package actor ReviewOutbox {
    package static let shared = ReviewOutbox()

    private struct State: Codable {
        var pending: [ReviewEvent] = []
        var undone: [UUID] = []
        var recent: [UUID] = [] // newest last; what an undo takes back
    }

    private var state = State()
    private var loaded = false
    private var flushing = false
    private let fileURL: URL
    private let api: TogetherAPI

    /// Upload once this many answers are waiting (sessions also flush on finish).
    private let flushThreshold = 20

    package init(api: TogetherAPI = .shared, fileURL: URL? = nil) {
        self.api = api
        self.fileURL = fileURL ?? {
            let dir = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
                .appendingPathComponent("Together", isDirectory: true)
            try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            return dir.appendingPathComponent("outbox.json")
        }()
    }

    private func load() {
        guard !loaded else { return }
        loaded = true
        if let data = try? Data(contentsOf: fileURL), let s = try? JSONDecoder().decode(State.self, from: data) {
            state = s
        }
    }

    private func save() {
        do {
            try JSONEncoder().encode(state).write(to: fileURL, options: .atomic)
        } catch {
            log.error("save outbox: \(error.localizedDescription)")
        }
    }

    package var pendingCount: Int {
        load()
        return state.pending.count + state.undone.count
    }

    /// Records one answer. Flushes in the background once enough are waiting.
    package func record(_ event: ReviewEvent) {
        guard TogetherSettings.isSignedIn else { return }
        load()
        state.pending.append(event)
        state.recent.append(event.id)
        if state.recent.count > 100 { state.recent.removeFirst(state.recent.count - 100) }
        save()
        if state.pending.count >= flushThreshold {
            Task { await self.flush() }
        }
    }

    /// Takes back the most recent answer (Anki's undo).
    package func undoLast() {
        load()
        guard let id = state.recent.popLast() else { return }
        if let i = state.pending.firstIndex(where: { $0.id == id }) {
            state.pending.remove(at: i) // never left the phone
        } else {
            state.undone.append(id)
        }
        save()
    }

    /// Uploads everything waiting, plus today's remaining-due count when known.
    @discardableResult
    package func flush(remainingDue: Int? = nil) async -> Bool {
        guard TogetherSettings.isSignedIn, !flushing else { return false }
        load()
        flushing = true
        defer { flushing = false }
        let day = remainingDue.map { DayStatus(localDay: TogetherSettings.studyDay(), remainingDue: $0) }
        if state.pending.isEmpty && state.undone.isEmpty && day == nil { return true }
        do {
            var sentDay = false
            repeat {
                let events = Array(state.pending.prefix(400))
                let undone = Array(state.undone.prefix(100))
                let batch = ReviewBatch(events: events, undone: undone, day: sentDay ? nil : day)
                _ = try await api.upload(batch)
                sentDay = true
                let sentIDs = Set(events.map(\.id))
                state.pending.removeAll { sentIDs.contains($0.id) }
                state.undone.removeAll { undone.contains($0) }
                save()
            } while !state.pending.isEmpty || !state.undone.isEmpty
            return true
        } catch let e as TogetherError where e.status == 400 {
            // A batch the server will never accept (e.g. a clock far off): drop it rather than block forever.
            log.error("server rejected outbox batch, dropping: \(e.message)")
            state.pending.removeFirst(min(400, state.pending.count))
            state.undone.removeAll()
            save()
            return false
        } catch {
            log.info("outbox upload deferred: \(error.localizedDescription)")
            return false
        }
    }

    /// Forget everything (sign-out, account deletion).
    package func clear() {
        state = State()
        loaded = true
        save()
    }
}
