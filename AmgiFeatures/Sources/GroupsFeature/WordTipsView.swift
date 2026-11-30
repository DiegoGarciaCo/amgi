//
//  WordTipsView.swift
//  GroupsFeature
//
//  Memory tricks for one word: read them, mark one helpful, write or edit
//  yours, and report or block when someone posts something they shouldn't.
//

import SwiftUI
import TogetherKit

struct WordTipsView: View {
    let deckID: UUID
    let noteGUID: String
    let label: String

    @Environment(TogetherSession.self) private var session
    @State private var tips: [MemoryTip] = []
    @State private var draft = ""
    @State private var editing = false
    @State private var message: String?
    @State private var reporting: MemoryTip?
    @State private var reportReason = ""

    var body: some View {
        List {
            Section {
                Text(label).font(.largeTitle).frame(maxWidth: .infinity, alignment: .center).padding(.vertical, 8)
            }
            Section("Memory tricks") {
                if tips.isEmpty { Text("No tricks yet. Be the first.").foregroundStyle(.secondary) }
                ForEach(tips) { tip in tipRow(tip) }
            }
            Section(tips.contains(where: \.mine) ? "Your trick" : "Add yours") {
                TextField("How do you remember it?", text: $draft, axis: .vertical)
                    .lineLimit(2...6)
                Button(tips.contains(where: \.mine) ? "Save changes" : "Share trick") { Task { await save() } }
                    .disabled(draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }
            if let message { Section { Text(message).foregroundStyle(.secondary) } }
        }
        .navigationTitle("Memory tricks")
        .task { await load() }
        .refreshable { await load() }
        .alert("Report this trick?", isPresented: Binding(get: { reporting != nil }, set: { if !$0 { reporting = nil } })) {
            TextField("What's wrong? (optional)", text: $reportReason)
            Button("Report", role: .destructive) {
                if let t = reporting { Task { await report(t) } }
            }
            Button("Cancel", role: .cancel) { reporting = nil }
        } message: {
            Text("The group owner is told. Tricks reported by three people are hidden.")
        }
    }

    private func tipRow(_ tip: MemoryTip) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(tip.body)
            HStack {
                Text("\(tip.author.emoji) \(tip.author.displayName)").font(.caption).foregroundStyle(.secondary)
                Spacer()
                if !tip.mine {
                    Button {
                        Task { await toggleHelpful(tip) }
                    } label: {
                        Label("\(tip.helpful)", systemImage: tip.iFoundHelpful ? "hand.thumbsup.fill" : "hand.thumbsup")
                    }
                    .buttonStyle(.borderless)
                } else if tip.helpful > 0 {
                    Label("\(tip.helpful)", systemImage: "hand.thumbsup").font(.caption).foregroundStyle(.secondary)
                }
            }
        }
        .swipeActions {
            if tip.canDelete {
                Button("Delete", role: .destructive) { Task { await delete(tip) } }
            }
            if !tip.mine {
                Button("Report") { reportReason = ""; reporting = tip }.tint(.orange)
            }
        }
        .contextMenu {
            if !tip.mine {
                Button("Report", systemImage: "flag") { reportReason = ""; reporting = tip }
                Button("Block \(tip.author.displayName)", systemImage: "hand.raised", role: .destructive) {
                    Task { await block(tip.author) }
                }
            }
            if tip.canDelete {
                Button("Delete", systemImage: "trash", role: .destructive) { Task { await delete(tip) } }
            }
        }
    }

    private func load() async {
        do {
            tips = try await TogetherAPI.shared.tips(deck: deckID, guid: noteGUID)
            if !editing, let mine = tips.first(where: \.mine) { draft = mine.body }
        } catch { message = session.handle(error) }
    }

    private func save() async {
        editing = false
        do {
            _ = try await TogetherAPI.shared.saveTip(deck: deckID, guid: noteGUID, body: draft)
            message = "Shared. Anyone stuck on this word gets a heads-up."
            await load()
        } catch { message = session.handle(error) }
    }

    private func toggleHelpful(_ tip: MemoryTip) async {
        do {
            _ = try await TogetherAPI.shared.setHelpful(tip.id, !tip.iFoundHelpful)
            await load()
        } catch { message = session.handle(error) }
    }

    private func report(_ tip: MemoryTip) async {
        reporting = nil
        do {
            let hidden = try await TogetherAPI.shared.report(tip: tip.id, reason: reportReason)
            message = hidden ? "Reported and hidden." : "Reported. Thanks for keeping the group friendly."
            await load()
        } catch { message = session.handle(error) }
    }

    private func delete(_ tip: MemoryTip) async {
        do {
            try await TogetherAPI.shared.deleteTip(tip.id)
            if tip.mine { draft = "" }
            await load()
        } catch { message = session.handle(error) }
    }

    private func block(_ person: TipPerson) async {
        do {
            try await TogetherAPI.shared.block(person.userId)
            message = "Blocked \(person.displayName). You won't see their tricks, requests or feed items, and they can't nudge or cheer you."
            await load()
        } catch { message = session.handle(error) }
    }
}
