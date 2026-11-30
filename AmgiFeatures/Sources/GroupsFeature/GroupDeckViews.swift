//
//  GroupDeckViews.swift
//  GroupsFeature
//
//  Shared group decks: share one of your decks, import the group's deck (and
//  its updates), everyone's progress and pace, the group's hardest words with
//  memory tricks, help requests, and one person's struggles.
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
    @State private var updatedNote: String?
    @State private var showShare = false

    var body: some View {
        List {
            if let updatedNote {
                Section { Label(updatedNote, systemImage: "arrow.triangle.2.circlepath").foregroundStyle(.green) }
            }
            Section {
                ForEach(decks) { d in
                    NavigationLink {
                        GroupDeckDetailView(deckID: d.id)
                    } label: {
                        VStack(alignment: .leading, spacing: 2) {
                            HStack {
                                Text(d.name).font(.headline)
                                if d.updateAvailable {
                                    Text("Update").font(.caption2.bold()).padding(.horizontal, 6).padding(.vertical, 2)
                                        .background(.blue.opacity(0.15), in: Capsule()).foregroundStyle(.blue)
                                }
                            }
                            Text("\(d.mySeenCards ?? 0) of \(d.cardCount) cards seen by you")
                                .font(.caption).foregroundStyle(.secondary)
                        }
                    }
                }
                if decks.isEmpty {
                    Text("Share a deck so everyone studies the same cards. Then you can see each other's pace and help with the words someone keeps missing.")
                        .foregroundStyle(.secondary)
                }
            }
            Section {
                Button("Share one of my decks", systemImage: "square.and.arrow.up") { showShare = true }
            }
            if let error { Section { Text(error).foregroundStyle(.red) } }
        }
        .task { await load(autoUpdate: true) }
        .refreshable { await load(autoUpdate: true) }
        .sheet(isPresented: $showShare) { ShareDeckSheet(groupID: groupID) { await load(autoUpdate: false) } }
    }

    private func load(autoUpdate: Bool) async {
        if autoUpdate {
            let names = await DeckInstaller.updateAll(groupID: groupID)
            if !names.isEmpty { updatedNote = "Updated " + names.joined(separator: ", ") }
        }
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
            let created = try await TogetherAPI.shared.createDeck(group: groupID, name: deck.name, description: "")
            try await DeckInstaller.publish(groupDeckID: created.id, localDeckID: deck.id, localName: deck.fullName) { status = $0 }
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
    @Dependency(\.decksService) private var decksService
    @State private var deck: GroupDeckDetail?
    @State private var words: [HardWord] = []
    @State private var requests: [HelpRequest] = []
    @State private var message: String?
    @State private var working: String?
    @State private var autoUpdate = TogetherSettings.autoUpdateDecks
    @State private var editingTarget = false
    @State private var targetDate = Calendar.current.date(byAdding: .month, value: 3, to: .now) ?? .now
    @State private var asking = false
    @State private var helpMessage = ""

    var body: some View {
        List {
            if let deck {
                packageSection(deck)
                paceSection(deck)
                Section("Progress") {
                    ForEach(deck.members) { m in
                        NavigationLink {
                            MemberStrugglesView(deckID: deckID, member: m)
                        } label: { progressRow(m, total: deck.cardCount) }
                    }
                }
                helpSection
            }
            Section {
                if words.isEmpty { Text("No one is struggling right now 🎉").foregroundStyle(.secondary) }
                ForEach(words) { w in
                    NavigationLink {
                        WordTipsView(deckID: deckID, noteGUID: w.noteGuid, label: w.label)
                    } label: { hardWordRow(w) }
                }
            } header: {
                Text("Hardest words for the group")
            } footer: {
                Text("Only people who share word-level progress are listed (Together settings).")
            }
            if let message { Section { Text(message).foregroundStyle(.secondary) } }
        }
        .navigationTitle(deck?.name ?? "Deck")
        .task { await load() }
        .refreshable { await load() }
        .sheet(isPresented: $editingTarget) { targetSheet }
        .alert("Ask the group for help", isPresented: $asking) {
            TextField("Add a note (optional)", text: $helpMessage)
            Button("Send") { Task { await askForHelp() } }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("Shares the words you're stuck on in this deck with the group, and pings whoever knows them well.")
        }
    }

    // MARK: Package and updates

    @ViewBuilder private func packageSection(_ deck: GroupDeckDetail) -> some View {
        Section {
            if deck.hasPackage {
                if deck.updateAvailable == true {
                    Button(working ?? "Update to the latest version", systemImage: "arrow.down.circle.fill") {
                        Task { await install(deck) }
                    }
                    .disabled(working != nil)
                    .foregroundStyle(.blue)
                } else if (deck.myInstalledVersion ?? 0) == 0 {
                    Button(working ?? "Import this deck", systemImage: "square.and.arrow.down") {
                        Task { await install(deck) }
                    }
                    .disabled(working != nil)
                } else {
                    Label("You have the latest version", systemImage: "checkmark.circle").foregroundStyle(.secondary)
                }
                Toggle("Update group decks automatically", isOn: $autoUpdate)
                    .onChange(of: autoUpdate) { _, on in TogetherSettings.autoUpdateDecks = on }
            }
            if deck.canEdit, let local = TogetherSettings.localDeck(for: deckID) {
                Button(working ?? "Publish an update from my copy", systemImage: "arrow.up.circle") {
                    Task { await publish(deck, localID: local) }
                }
                .disabled(working != nil)
            }
            Text("\(deck.noteCount) notes · \(deck.cardCount) cards · version \(deck.version)").foregroundStyle(.secondary)
        } footer: {
            Text("Updates bring in fixes from whoever shared the deck. Your progress is kept.")
        }
    }

    private func install(_ deck: GroupDeckDetail) async {
        working = "Importing…"
        defer { working = nil }
        do {
            let log = try await DeckInstaller.install(deckID: deckID, name: deck.name, version: deck.version)
            message = log.isEmpty ? "Imported. Find it in your Library." : log
            await load()
        } catch { message = session.handle(error) }
    }

    private func publish(_ deck: GroupDeckDetail, localID: Int64) async {
        let service = decksService
        let local = try? await backendOffload { try service.fetchTree() }
        func find(_ nodes: [DeckTreeNode]) -> DeckTreeNode? {
            for n in nodes {
                if n.id.rawValue == localID { return n }
                if let c = find(n.children) { return c }
            }
            return nil
        }
        guard let node = find(local ?? []) else {
            message = "Couldn't find the deck you shared on this phone."
            return
        }
        do {
            try await DeckInstaller.publish(groupDeckID: deckID, localDeckID: node.id, localName: node.fullName) { working = $0 }
            working = nil
            message = "Published. Everyone gets a heads-up to update."
            await load()
        } catch {
            working = nil
            message = session.handle(error)
        }
    }

    // MARK: Pace

    @ViewBuilder private func paceSection(_ deck: GroupDeckDetail) -> some View {
        Section {
            if let t = deck.targetDate, let date = TogetherDay.date(t) {
                HStack {
                    Label("Finish by", systemImage: "flag.checkered")
                    Spacer()
                    Text(date, format: .dateTime.month(.abbreviated).day().year())
                }
            }
            if deck.canEdit {
                Button(deck.targetDate == nil ? "Set a group target date" : "Change target date") {
                    if let t = deck.targetDate, let d = TogetherDay.date(t) { targetDate = d }
                    editingTarget = true
                }
            }
        } header: {
            Text("Pace")
        } footer: {
            Text("Pace is new cards a day over the last two weeks.")
        }
    }

    private var targetSheet: some View {
        NavigationStack {
            Form {
                DatePicker("Finish by", selection: $targetDate, in: Date.now..., displayedComponents: .date)
                    .datePickerStyle(.graphical)
                Button("Clear target date", role: .destructive) { Task { await saveTarget(nil) } }
            }
            .navigationTitle("Group target")
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { editingTarget = false } }
                ToolbarItem(placement: .confirmationAction) { Button("Save") { Task { await saveTarget(targetDate) } } }
            }
        }
        .presentationDetents([.large])
    }

    private func saveTarget(_ date: Date?) async {
        editingTarget = false
        do { deck = try await TogetherAPI.shared.setTarget(deckID, date: date) } catch { message = session.handle(error) }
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
            if let pace = m.pace {
                HStack(spacing: 6) {
                    Text(pace.summary)
                    if let on = pace.onTrack, !pace.finished {
                        Text(on ? "On track" : "Behind").bold().foregroundStyle(on ? Color.green : Color.orange)
                    }
                }
                .font(.caption2).foregroundStyle(.secondary)
                if let req = pace.requiredPerDay, pace.onTrack == false {
                    Text("Needs ~\(Int(req.rounded(.up))) new/day to hit the target")
                        .font(.caption2).foregroundStyle(.orange)
                }
            }
        }
    }

    // MARK: Words and help

    private func hardWordRow(_ w: HardWord) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack {
                Text(w.label).font(.headline)
                Spacer()
                if let n = w.tips, n > 0 {
                    Label("\(n)", systemImage: "lightbulb").font(.caption).foregroundStyle(.yellow)
                }
            }
            Text("Struggling: " + w.struggling.map(\.displayName).joined(separator: ", "))
                .font(.caption).foregroundStyle(.red)
            if !w.strong.isEmpty {
                Text("Knows it well: " + w.strong.map(\.displayName).joined(separator: ", "))
                    .font(.caption).foregroundStyle(.green)
            }
        }
    }

    @ViewBuilder private var helpSection: some View {
        Section {
            ForEach(requests) { r in
                VStack(alignment: .leading, spacing: 6) {
                    Text(r.mine ? "You asked for help" : "\(r.from.emoji) \(r.from.displayName) asked for help").font(.subheadline.bold())
                    if !r.message.isEmpty { Text(r.message).font(.callout) }
                    ForEach(r.words) { w in
                        NavigationLink {
                            WordTipsView(deckID: deckID, noteGUID: w.noteGuid, label: w.label)
                        } label: {
                            HStack {
                                Text(w.label)
                                Spacer()
                                if w.iKnowIt && !r.mine { Text("You know this").font(.caption).foregroundStyle(.green) }
                                if w.tips > 0 { Label("\(w.tips)", systemImage: "lightbulb").font(.caption) }
                            }
                        }
                    }
                    if r.mine {
                        Button("Mark as solved") { Task { await resolve(r) } }.font(.caption)
                    }
                }
            }
            Button("Ask for help with my hard words", systemImage: "hand.raised") {
                helpMessage = ""
                asking = true
            }
        } header: {
            Text("Help requests")
        }
    }

    private func askForHelp() async {
        do {
            _ = try await TogetherAPI.shared.askForHelp(deck: deckID, message: helpMessage)
            message = "Sent. Whoever knows these words well gets a ping."
            await load()
        } catch { message = session.handle(error) }
    }

    private func resolve(_ r: HelpRequest) async {
        do {
            try await TogetherAPI.shared.resolveHelp(r.id)
            await load()
        } catch { message = session.handle(error) }
    }

    private func load() async {
        await ReviewOutbox.shared.flush()
        do {
            async let d = TogetherAPI.shared.deck(deckID)
            async let w = TogetherAPI.shared.hardWords(deck: deckID)
            async let h = TogetherAPI.shared.openHelp(deck: deckID)
            deck = try await d
            words = (try? await w) ?? []
            requests = (try? await h) ?? []
        } catch { message = session.handle(error) }
    }
}

struct MemberStrugglesView: View {
    let deckID: UUID
    let member: DeckMemberProgress

    @Environment(TogetherSession.self) private var session
    @State private var words: [Struggle] = []
    @State private var hidden = false
    @State private var error: String?

    private var isMe: Bool { member.userId == session.user?.id }

    var body: some View {
        List {
            if let pace = member.pace {
                Section("Pace") { Text(pace.summary) }
            }
            Section(isMe ? "Words you keep missing" : "Words \(member.displayName) keeps missing") {
                if hidden {
                    Text("\(member.displayName) keeps word-level progress private.").foregroundStyle(.secondary)
                } else if words.isEmpty {
                    Text(isMe ? "Nothing you're stuck on lately 💪" : "Nothing \(member.displayName) is stuck on lately 💪")
                        .foregroundStyle(.secondary)
                }
                ForEach(words) { w in
                    NavigationLink {
                        WordTipsView(deckID: deckID, noteGUID: w.noteGuid, label: w.label)
                    } label: {
                        VStack(alignment: .leading, spacing: 4) {
                            HStack {
                                Text(w.label).font(.headline)
                                Spacer()
                                if let n = w.tips, n > 0 { Label("\(n)", systemImage: "lightbulb").font(.caption) }
                            }
                            Text("Missed \(w.agains)× in 2 weeks" + (w.lapses > 2 ? " · forgotten \(w.lapses)× overall" : ""))
                                .font(.caption).foregroundStyle(.secondary)
                            if !w.strong.isEmpty {
                                Text("Could help: " + w.strong.map(\.displayName).joined(separator: ", "))
                                    .font(.caption).foregroundStyle(.green)
                            }
                        }
                    }
                }
            }
            if !isMe {
                Section {
                    Button("Block \(member.displayName)", role: .destructive) {
                        Task {
                            do {
                                try await TogetherAPI.shared.block(member.userId)
                                error = "Blocked. Unblock any time in Together settings."
                            } catch { self.error = session.handle(error) }
                        }
                    }
                } footer: {
                    Text("You won't see their tricks, requests or feed items, and they can't nudge or cheer you. They aren't told.")
                }
            }
            if let error { Text(error).foregroundStyle(.secondary) }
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
