//
//  DeckInstaller.swift
//  GroupsFeature
//
//  Importing a group deck (first time or an update) and publishing a new
//  version of a deck you shared. Anki's importer matches notes by GUID, so an
//  update fixes typos in place and keeps everyone's review history.
//

import AnkiBackend
import AnkiClients
import AnkiKit
import AnkiServices
import AppShared
import Dependencies
import Foundation
import TogetherKit

@MainActor
enum DeckInstaller {
    /// Downloads and imports the deck's current package, then tells the server which version you have.
    static func install(deckID: UUID, name: String, version: Int) async throws -> String {
        @Dependency(\.importExportService) var importExport
        @Dependency(\.collectionStore) var collectionStore
        let file = try await TogetherAPI.shared.downloadPackage(deckID, name: name)
        defer { try? FileManager.default.removeItem(at: file) }
        let path = file.path
        let service = importExport
        let log = try await backendOffload { try service.importAnkiPackage(path) }
        collectionStore.invalidateAll()
        try await TogetherAPI.shared.markInstalled(deckID, version: version)
        return log
    }

    /// Auto-update: imports every group deck with a newer version waiting. Returns the names updated.
    static func updateAll(groupID: UUID) async -> [String] {
        guard TogetherSettings.autoUpdateDecks,
              let decks = try? await TogetherAPI.shared.decks(group: groupID) else { return [] }
        var updated: [String] = []
        for d in decks where d.updateAvailable {
            if (try? await install(deckID: d.id, name: d.name, version: d.version)) != nil {
                updated.append(d.name)
            }
        }
        return updated
    }

    /// Exports the local deck (without your scheduling), uploads it and refreshes the note list.
    static func publish(groupDeckID: UUID, localDeckID: DeckID, localName: String, status: (String) -> Void) async throws {
        @Dependency(\.notesService) var notesService
        @Dependency(\.cardClient) var cardClient
        status("Exporting \(localName)…")
        let file = try await backendOffload {
            try ImportHelper.exportDeck(deckId: localDeckID, deckName: localName, withScheduling: false, withDeckConfigs: true, withMedia: true)
        }
        defer { try? FileManager.default.removeItem(at: file) }
        status("Reading notes…")
        let service = notesService
        let escaped = localName.replacingOccurrences(of: "\"", with: "\\\"")
        let notes = try await backendOffload {
            let ids = try service.searchNoteIds("deck:\"\(escaped)\"")
            return try ids.map { try service.getNote($0) }
        }
        var deckNotes: [DeckNote] = []
        deckNotes.reserveCapacity(notes.count)
        for n in notes {
            let cards = (try? await cardClient.fetchByNote(n.id).count) ?? 1
            deckNotes.append(DeckNote(guid: n.guid, label: n.sfld, cards: max(cards, 1)))
        }
        status("Uploading…")
        _ = try await TogetherAPI.shared.uploadPackage(groupDeckID, file: file)
        _ = try await TogetherAPI.shared.setDeckNotes(groupDeckID, notes: deckNotes)
        TogetherSettings.setLocalDeck(localDeckID.rawValue, for: groupDeckID)
    }
}
