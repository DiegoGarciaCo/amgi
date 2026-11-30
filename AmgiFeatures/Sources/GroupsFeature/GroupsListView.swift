//
//  GroupsListView.swift
//  GroupsFeature
//

import SwiftUI
import TogetherKit

struct GroupsListView: View {
    @Environment(TogetherSession.self) private var session
    @State private var groups: [GroupSummaryRow] = []
    @State private var stats: MyStats?
    @State private var error: String?
    @State private var showCreate = false
    @State private var showJoin = false
    @State private var showSettings = false

    var body: some View {
        List {
            if let stats {
                Section {
                    HStack(spacing: 24) {
                        statTile("\(stats.currentStreak)", "day streak", "flame.fill")
                        statTile("\(stats.today.reviews)", "reviews today", "checkmark.circle")
                        statTile(stats.today.cleared ? "Done" : "—", "today's cards", "star")
                    }
                    .frame(maxWidth: .infinity)
                }
            }
            Section("Your groups") {
                if groups.isEmpty {
                    Text("Create a group and share its invite code, or join a friend's.")
                        .foregroundStyle(.secondary)
                }
                ForEach(groups) { g in
                    NavigationLink(value: g.id) {
                        HStack {
                            Text(g.emoji).font(.title2)
                            VStack(alignment: .leading) {
                                Text(g.name).font(.headline)
                                Text("\(g.memberCount) member\(g.memberCount == 1 ? "" : "s")")
                                    .font(.caption).foregroundStyle(.secondary)
                            }
                        }
                    }
                }
            }
            if let error {
                Section { Text(error).foregroundStyle(.red) }
            }
        }
        .navigationTitle("Groups")
        .navigationDestination(for: UUID.self) { GroupDetailView(groupID: $0) }
        .toolbar {
            ToolbarItem(placement: .topBarLeading) {
                Button { showSettings = true } label: { Image(systemName: "person.crop.circle") }
            }
            ToolbarItem(placement: .topBarTrailing) {
                Menu {
                    Button("Create a group", systemImage: "plus") { showCreate = true }
                    Button("Join with a code", systemImage: "person.badge.plus") { showJoin = true }
                } label: { Image(systemName: "plus") }
            }
        }
        .refreshable { await load() }
        .task { await load() }
        .sheet(isPresented: $showCreate) { CreateGroupSheet { await load() } }
        .sheet(isPresented: $showJoin) { JoinGroupSheet { await load() } }
        .sheet(isPresented: $showSettings) { NavigationStack { TogetherSettingsView() } }
    }

    private func statTile(_ value: String, _ label: String, _ icon: String) -> some View {
        VStack(spacing: 4) {
            Image(systemName: icon).foregroundStyle(.orange)
            Text(value).font(.title3.bold())
            Text(label).font(.caption2).foregroundStyle(.secondary)
        }
    }

    private func load() async {
        await ReviewOutbox.shared.flush()
        do {
            async let g = TogetherAPI.shared.groups()
            async let s = TogetherAPI.shared.myStats()
            groups = try await g
            stats = try? await s
            error = nil
        } catch {
            self.error = session.handle(error)
        }
    }
}

private struct CreateGroupSheet: View {
    let onDone: () async -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var emoji = "📚"
    @State private var error: String?

    var body: some View {
        NavigationStack {
            Form {
                TextField("Group name (e.g. Hebrew crew)", text: $name)
                TextField("Emoji", text: $emoji)
                if let error { Text(error).foregroundStyle(.red) }
            }
            .navigationTitle("New group")
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Create") {
                        Task {
                            do {
                                _ = try await TogetherAPI.shared.createGroup(name: name, emoji: emoji)
                                await onDone()
                                dismiss()
                            } catch { self.error = error.localizedDescription }
                        }
                    }
                    .disabled(name.trimmingCharacters(in: .whitespaces).isEmpty)
                }
            }
        }
    }
}

private struct JoinGroupSheet: View {
    let onDone: () async -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var code = ""
    @State private var error: String?

    var body: some View {
        NavigationStack {
            Form {
                TextField("Invite code", text: $code)
                    .textInputAutocapitalization(.characters)
                    .autocorrectionDisabled()
                    .font(.title3.monospaced())
                if let error { Text(error).foregroundStyle(.red) }
            }
            .navigationTitle("Join a group")
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Join") {
                        Task {
                            do {
                                _ = try await TogetherAPI.shared.joinGroup(code: code)
                                await onDone()
                                dismiss()
                            } catch { self.error = error.localizedDescription }
                        }
                    }
                    .disabled(code.count < 8)
                }
            }
        }
    }
}
