//
//  GroupDeckViews.swift
//  GroupsFeature
//
//  Shared group decks: share one of your decks, import the group's deck,
//  everyone's progress, the group's hardest words, and one person's struggles.
//

import AnkiBackend
import AnkiKit
import AnkiServices
import AppShared
import Dependencies
import SwiftUI
import TogetherKit

struct GroupDecksView: View {
    let groupID: UUID

    @Environment(TogetherSession.self) private var session
    @State private var decks: [GroupDeck] = []
    @State private var error: String?
    @State private var showShare = false

    var body: some View {
        List {
            Section {
                ForEach(decks) { d in
                    NavigationLink {
                        GroupDeckDetailView(deckID: d.id)
                    } label: {
                        VStack(alignment: .leading) {
                            Text(d.name).font(.headline)
                            Text("\(d.mySeenCards ?? 0) of \(d.cardCount) cards seen by you")
                                .font(.caption).foregroundStyle(.secondary)
                        }
                    }
                }
                if decks.isEmpty {
                    Text("Share a deck so everyone studies the same cards. Then you'll see who's struggling with which words.")
                        .foregroundStyle(.secondary)
                }
            }
            Section {
                Button("Share one of my decks", systemImage: "square.and.arrow.up") { showShare = true }
            }
            if let error { Section { Text(error).foregroundStyle(.red) } }
        }
        .task { await load() }
        .refreshable { await load() }
        .sheet(isPresented: $showShare) { ShareDeckSheet(groupID: groupID) { await load() } }
    }

    private func load() async {
        do { decks = try await TogetherAPI.shared.decks(group: groupID) } catch { self.error = session.handle(error) }
    }
}

/// Picks a local deck, exports it without your scheduling (friends start fresh),
/// uploads it, then sends its note list so progress can be matched by note GUID.
private struct ShareDeckSheet: View {
    let groupID: UUID
    let onDone: () async -> Void

    @Environment(\.dismiss) private var dismiss
    @Dependency(\.decksService) private var decksService
    @Dependency(\.notesService) private var notesService
    @Dependency(\.cardClient) private var cardClient
    @State private var local: [DeckTreeNode] = []
    @State private var selectedID: DeckID?
    @State private var status: String?
    @State private var busy = false

    var body: some View {
        NavigationStack {
            Form {
                Picker("Deck", selection: $selectedID) {
                    Text("Choose…").tag(DeckID?.none)
                    ForEach(flatten(local), id: \.id) { d in Text(d.fullName).tag(DeckID?.some(d.id)) }
                }
                if let status { Text(status).foregroundStyle(.secondary) }
            }
            .navigationTitle("Share a deck")
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() }.disabled(busy) }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Share") { Task { await share() } }.disabled(selectedID == nil || busy)
                }
            }
            .task {
                let service = decksService
                local = (try? await backendOffload { try service.fetchTree() }) ?? []
            }
        }
        .interactiveDismissDisabled(busy)
    }

    private func flatten(_ nodes: [DeckTreeNode]) -> [DeckTreeNode] {
        nodes.flatMap { [$0] + flatten($0.children) }
    }

    private func share() async {
        guard let deck = flatten(local).first(where: { $0.id == selectedID }) else { return }
        busy = true
        defer { busy = false }
        do {
            status = "Exporting \(deck.name)…"
            let id = deck.id, name = deck.fullName
            let file = try await backendOffload {
                try ImportHelper.exportDeck(deckId: id, deckName: name, withScheduling: false, withDeckConfigs: true, withMedia: true)
            }
            status = "Reading notes…"
            let notesService = notesService
            let notes = try await backendOffload {
                let ids = try notesService.searchNoteIds("deck:\"\(name.replacingOccurrences(of: "\"", with: "\\\""))\"")
                return try ids.map { try notesService.getNote($0) }
            }
            var deckNotes: [DeckNote] = []
            for n in notes {
                let cards = (try? await cardClient.fetchByNote(n.id).count) ?? 1
                deckNotes.append(DeckNote(guid: n.guid, label: n.sfld, cards: max(cards, 1)))
            }
            status = "Uploading…"
            let created = try await TogetherAPI.shared.createDeck(group: groupID, name: deck.name, description: "")
            _ = try await TogetherAPI.shared.uploadPackage(created.id, file: file)
            _ = try await TogetherAPI.shared.setDeckNotes(created.id, notes: deckNotes)
            try? FileManager.default.removeItem(at: file)
            await onDone()
            dismiss()
        } catch {
            status = error.localizedDescription
        }
    }
}

struct GroupDeckDetailView: View {
    let deckID: UUID

    @Environment(TogetherSession.self) private var session
    @Dependency(\.importExportService) private var importExport
    @Dependency(\.collectionStore) private var collectionStore
    @State private var deck: GroupDeckDetail?
    @State private var words: [HardWord] = []
    @State private var message: String?
    @State private var importing = false

    var body: some View {
        List {
            if let deck {
                Section {
                    if deck.hasPackage {
                        Button(importing ? "Importing…" : "Import this deck", systemImage: "square.and.arrow.down") {
                            Task { await importDeck(deck) }
                        }
                        .disabled(importing)
                    }
                    Text("\(deck.noteCount) notes · \(deck.cardCount) cards").foregroundStyle(.secondary)
                } footer: {
                    Text("Importing again later picks up fixes from whoever shared it; your progress is kept.")
                }
                Section("Progress") {
                    ForEach(deck.members) { m in
                        NavigationLink {
                            MemberStrugglesView(deckID: deckID, member: m)
                        } label: { progressRow(m, total: deck.cardCount) }
                    }
                }
            }
            Section("Hardest words for the group") {
                if words.isEmpty { Text("No one is struggling right now 🎉").foregroundStyle(.secondary) }
                ForEach(words) { w in
                    VStack(alignment: .leading, spacing: 4) {
                        Text(w.label).font(.headline)
                        Text("Struggling: " + w.struggling.map(\.displayName).joined(separator: ", "))
                            .font(.caption).foregroundStyle(.red)
                        if !w.strong.isEmpty {
                            Text("Knows it well: " + w.strong.map(\.displayName).joined(separator: ", ") + " — ask for a memory trick")
                                .font(.caption).foregroundStyle(.green)
                        }
                    }
                }
            }
            if let message { Section { Text(message).foregroundStyle(.secondary) } }
        }
        .navigationTitle(deck?.name ?? "Deck")
        .task { await load() }
        .refreshable { await load() }
    }

    private func progressRow(_ m: DeckMemberProgress, total: Int) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack {
                Text("\(m.emoji) \(m.displayName)")
                Spacer()
                Text(m.started ? "\(m.mature) known well" : "Not started").font(.caption).foregroundStyle(.secondary)
            }
            GeometryReader { geo in
                let w = geo.size.width / CGFloat(max(total, 1))
                HStack(spacing: 0) {
                    Rectangle().fill(.green).frame(width: w * CGFloat(m.mature))
                    Rectangle().fill(.mint).frame(width: w * CGFloat(m.young))
                    Rectangle().fill(.orange).frame(width: w * CGFloat(m.learning))
                    Rectangle().fill(.gray.opacity(0.2))
                }
            }
            .frame(height: 6)
            .clipShape(Capsule())
            if m.agains7d > 0 {
                Text("\(m.reviews7d) reviews this week · \(m.agains7d) misses").font(.caption2).foregroundStyle(.secondary)
            }
        }
    }

    private func load() async {
        await ReviewOutbox.shared.flush()
        do {
            async let d = TogetherAPI.shared.deck(deckID)
            async let w = TogetherAPI.shared.hardWords(deck: deckID)
            deck = try await d
            words = (try? await w) ?? []
        } catch { message = session.handle(error) }
    }

    private func importDeck(_ deck: GroupDeckDetail) async {
        importing = true
        defer { importing = false }
        do {
            let file = try await TogetherAPI.shared.downloadPackage(deckID, name: deck.name)
            let service = importExport
            let path = file.path
            let log = try await backendOffload { try service.importAnkiPackage(path) }
            try? FileManager.default.removeItem(at: file)
            collectionStore.invalidateAll()
            message = log.isEmpty ? "Imported. Find it in your Library." : log
        } catch {
            message = session.handle(error)
        }
    }
}

struct MemberStrugglesView: View {
    let deckID: UUID
    let member: DeckMemberProgress

    @Environment(TogetherSession.self) private var session
    @State private var words: [Struggle] = []
    @State private var hidden = false
    @State private var error: String?

    var body: some View {
        List {
            if hidden {
                Text("\(member.displayName) keeps their struggles private.").foregroundStyle(.secondary)
            } else if words.isEmpty {
                Text("Nothing \(member.displayName) is stuck on lately 💪").foregroundStyle(.secondary)
            }
            ForEach(words) { w in
                VStack(alignment: .leading, spacing: 4) {
                    Text(w.label).font(.headline)
                    Text("Missed \(w.agains)× in 2 weeks" + (w.lapses > 2 ? " · forgotten \(w.lapses)× overall" : ""))
                        .font(.caption).foregroundStyle(.secondary)
                    if !w.strong.isEmpty {
                        Text("Could help: " + w.strong.map(\.displayName).joined(separator: ", "))
                            .font(.caption).foregroundStyle(.green)
                    }
                }
            }
            if let error { Text(error).foregroundStyle(.red) }
        }
        .navigationTitle("\(member.emoji) \(member.displayName)")
        .task {
            do {
                let r = try await TogetherAPI.shared.struggles(deck: deckID, user: member.userId)
                words = r.words
                hidden = r.hidden
            } catch { self.error = session.handle(error) }
        }
    }
}
