//
//  GroupDetailView.swift
//  GroupsFeature
//
//  One group: Today (who's done, nudges, cheers, goal), Leaderboard, Decks, Feed.
//

import SwiftUI
import TogetherKit
import UIKit

struct GroupDetailView: View {
    let groupID: UUID

    private enum Pane: String, CaseIterable { case today = "Today", board = "Board", decks = "Decks", feed = "Feed" }

    @Environment(TogetherSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var section: Pane = .today
    @State private var group: GroupDetail?
    @State private var error: String?
    @State private var showInvite = false

    var body: some View {
        VStack(spacing: 0) {
            Picker("Section", selection: $section) {
                ForEach(Pane.allCases, id: \.self) { Text($0.rawValue).tag($0) }
            }
            .pickerStyle(.segmented)
            .padding([.horizontal, .top])

            switch section {
            case .today: GroupTodayView(groupID: groupID, isOwner: group?.isOwner ?? false)
            case .board: LeaderboardView(groupID: groupID)
            case .decks: GroupDecksView(groupID: groupID)
            case .feed: GroupFeedView(groupID: groupID)
            }
        }
        .navigationTitle(group.map { "\($0.emoji) \($0.name)" } ?? "Group")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Menu {
                    Button("Invite friends", systemImage: "person.badge.plus") { showInvite = true }
                    Button("Leave group", systemImage: "rectangle.portrait.and.arrow.right", role: .destructive) {
                        Task {
                            do {
                                try await TogetherAPI.shared.leaveGroup(groupID)
                                dismiss()
                            } catch { self.error = session.handle(error) }
                        }
                    }
                } label: { Image(systemName: "ellipsis.circle") }
            }
        }
        .task { await load() }
        .alert("Invite code", isPresented: $showInvite, presenting: group) { g in
            Button("Copy") { UIPasteboard.general.string = g.inviteCode }
            if g.isOwner {
                Button("New code", role: .destructive) {
                    Task { _ = try? await TogetherAPI.shared.rotateInvite(groupID); await load() }
                }
            }
            Button("Done", role: .cancel) {}
        } message: { g in
            Text("Friends join with \(g.inviteCode) from the Groups tab → + → Join with a code.")
        }
        .overlay(alignment: .bottom) {
            if let error { Text(error).font(.footnote).foregroundStyle(.red).padding() }
        }
    }

    private func load() async {
        do { group = try await TogetherAPI.shared.group(groupID) } catch { self.error = session.handle(error) }
    }
}

// MARK: - Today

struct GroupTodayView: View {
    let groupID: UUID
    let isOwner: Bool

    @Environment(TogetherSession.self) private var session
    @State private var today: GroupToday?
    @State private var suggestions: [HelpSuggestion] = []
    @State private var message: String?
    @State private var editingGoal = false
    @State private var goalText = ""

    var body: some View {
        List {
            if !suggestions.isEmpty {
                SwiftUI.Section("You could help") {
                    ForEach(suggestions) { sug in
                        NavigationLink {
                            SuggestionWordsView(suggestion: sug)
                        } label: {
                            VStack(alignment: .leading, spacing: 2) {
                                Text("\(sug.person.emoji) \(sug.message)")
                                Text(sug.deckName).font(.caption).foregroundStyle(.secondary)
                            }
                        }
                    }
                }
            }
            if let today {
                SwiftUI.Section {
                    HStack {
                        Label("\(today.groupStreak)-day group streak", systemImage: "flame.fill")
                            .foregroundStyle(today.groupStreak > 0 ? Color.orange : Color.secondary)
                        Spacer()
                        Text("\(today.studiedToday)/\(today.members.count) today").foregroundStyle(.secondary)
                    }
                    goalRow(today.goal)
                }
                SwiftUI.Section("Today") {
                    ForEach(today.members) { m in memberRow(m) }
                }
            } else {
                ProgressView()
            }
            if let message {
                SwiftUI.Section { Text(message).foregroundStyle(.secondary) }
            }
        }
        .refreshable { await load() }
        .task { await load() }
        .alert("Weekly goal", isPresented: $editingGoal) {
            TextField("Reviews per week", text: $goalText).keyboardType(.numberPad)
            Button("Save") { Task { await saveGoal(Int(goalText)) } }
            Button("No goal", role: .destructive) { Task { await saveGoal(nil) } }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("Total reviews for the whole group, Monday to Sunday.")
        }
    }

    @ViewBuilder private func goalRow(_ goal: WeeklyGoal) -> some View {
        if let target = goal.target {
            VStack(alignment: .leading, spacing: 6) {
                HStack {
                    Text("Weekly goal")
                    Spacer()
                    Text("\(goal.done) / \(target)").monospacedDigit()
                }
                ProgressView(value: min(Double(goal.done) / Double(max(target, 1)), 1))
                    .tint(goal.done >= target ? .green : .accentColor)
            }
            .contentShape(Rectangle())
            .onTapGesture { if isOwner { goalText = "\(target)"; editingGoal = true } }
        } else if isOwner {
            Button("Set a weekly group goal") { goalText = ""; editingGoal = true }
        } else {
            Text("\(goal.done) reviews together this week").foregroundStyle(.secondary)
        }
    }

    private func memberRow(_ m: MemberToday) -> some View {
        let isMe = m.userId == session.user?.id
        return HStack {
            Text(m.emoji).font(.title3)
            VStack(alignment: .leading) {
                Text(isMe ? "\(m.displayName) (you)" : m.displayName)
                Text(status(m)).font(.caption).foregroundStyle(.secondary)
            }
            Spacer()
            if m.streak > 0 {
                Label("\(m.streak)", systemImage: "flame").font(.caption).foregroundStyle(.orange)
            }
            if !isMe {
                if m.studied {
                    Menu {
                        ForEach(CheerEmoji.allCases, id: \.self) { e in
                            Button(e.rawValue) { Task { await cheer(m, e) } }
                        }
                    } label: { Text("Cheer") }
                    .buttonStyle(.bordered)
                } else {
                    Button("Nudge") { Task { await nudge(m) } }
                        .buttonStyle(.borderedProminent)
                }
            }
        }
    }

    private func status(_ m: MemberToday) -> String {
        if m.cleared { return "Cleared today's cards ✅" }
        if m.studied {
            if let left = m.remainingDue, left > 0 { return "\(m.reviews) reviews · \(left) left" }
            return "\(m.reviews) reviews"
        }
        return "Hasn't studied yet"
    }

    private func load() async {
        await ReviewOutbox.shared.flush()
        do {
            async let t = TogetherAPI.shared.today(groupID)
            async let sg = TogetherAPI.shared.suggestions(group: groupID)
            today = try await t
            suggestions = (try? await sg) ?? []
        } catch { message = session.handle(error) }
    }

    private func nudge(_ m: MemberToday) async {
        do {
            try await TogetherAPI.shared.nudge(group: groupID, user: m.userId)
            message = "Nudged \(m.displayName) 👀"
        } catch { message = session.handle(error) }
    }

    private func cheer(_ m: MemberToday, _ e: CheerEmoji) async {
        do {
            try await TogetherAPI.shared.cheer(group: groupID, user: m.userId, emoji: e)
            message = "Sent \(e.rawValue) to \(m.displayName)"
        } catch { message = session.handle(error) }
    }

    private func saveGoal(_ n: Int?) async {
        do { today = try await TogetherAPI.shared.setGoal(groupID, weeklyReviews: n) } catch { message = session.handle(error) }
    }
}

// MARK: - Leaderboard

struct LeaderboardView: View {
    let groupID: UUID

    @Environment(TogetherSession.self) private var session
    @State private var period: LeaderboardPeriod = .week
    @State private var metric: LeaderboardMetric = .consistency
    @State private var board: Leaderboard?
    @State private var error: String?

    var body: some View {
        List {
            SwiftUI.Section {
                Picker("Period", selection: $period) {
                    Text("This week").tag(LeaderboardPeriod.week)
                    Text("This month").tag(LeaderboardPeriod.month)
                    Text("All time").tag(LeaderboardPeriod.all)
                }
                Picker("Rank by", selection: $metric) {
                    ForEach(LeaderboardMetric.allCases, id: \.self) { Text($0.title).tag($0) }
                }
            } footer: {
                if metric == .consistency {
                    Text("Days cleared: the days someone finished all their due cards. Steady beats cramming.")
                }
            }
            if let board {
                SwiftUI.Section {
                    ForEach(board.entries) { e in
                        HStack {
                            Text(medal(e.rank)).frame(width: 32)
                            Text(e.emoji)
                            Text(e.displayName).fontWeight(e.userId == session.user?.id ? .bold : .regular)
                            Spacer()
                            Text(value(e)).monospacedDigit().foregroundStyle(.secondary)
                        }
                    }
                }
            }
            if let error { SwiftUI.Section { Text(error).foregroundStyle(.red) } }
        }
        .task(id: "\(period.rawValue)-\(metric.rawValue)") { await load() }
        .refreshable { await load() }
    }

    private func medal(_ rank: Int) -> String {
        switch rank { case 1: "🥇"; case 2: "🥈"; case 3: "🥉"; default: "\(rank)" }
    }

    private func value(_ e: LeaderboardEntry) -> String {
        switch metric {
        case .consistency: "\(e.daysCleared) days"
        case .reviews: "\(e.reviews)"
        case .time: "\(e.studyMinutes) min"
        case .streak: "\(e.streak) 🔥"
        case .retention: e.retention.map { "\(Int(($0 * 100).rounded()))%" } ?? "—"
        }
    }

    private func load() async {
        do { board = try await TogetherAPI.shared.leaderboard(groupID, period: period, metric: metric) } catch { self.error = session.handle(error) }
    }
}

// MARK: - Feed

struct GroupFeedView: View {
    let groupID: UUID

    @Environment(TogetherSession.self) private var session
    @State private var items: [FeedItem] = []
    @State private var error: String?
    @State private var reachedEnd = false

    var body: some View {
        List {
            ForEach(items) { item in
                VStack(alignment: .leading, spacing: 2) {
                    Text(describe(item))
                    Text(item.createdAt, style: .relative).font(.caption2).foregroundStyle(.secondary)
                }
                .onAppear { if item.id == items.last?.id { Task { await loadMore() } } }
            }
            if items.isEmpty { Text("Nothing yet. Study something!").foregroundStyle(.secondary) }
            if let error { Text(error).foregroundStyle(.red) }
        }
        .refreshable { await load() }
        .task { await load() }
    }

    private func name(_ p: FeedPerson?) -> String { p.map { "\($0.emoji) \($0.displayName)" } ?? "Someone" }

    private func describe(_ i: FeedItem) -> String {
        let data = i.data ?? [:]
        switch i.kind {
        case "joined": return "\(name(i.actor)) joined the group"
        case "left": return "\(name(i.actor)) left the group"
        case "cleared": return "\(name(i.actor)) cleared today's cards ✅"
        case "streak": return "\(name(i.actor)) hit a \(data["days"]?.int ?? 0)-day streak 🔥"
        case "nudge": return "\(name(i.actor)) nudged \(name(i.target)) 👀"
        case "cheer": return "\(name(i.actor)) cheered \(name(i.target)) \(data["emoji"]?.string ?? "🎉")"
        case "goal_reached": return "🎯 The group hit its weekly goal of \(data["goal"]?.int ?? 0) reviews"
        case "deck_added": return "\(name(i.actor)) shared the deck “\(data["name"]?.string ?? "")”"
        case "recap": return "📊 Weekly recap: \(data["total_reviews"]?.int ?? 0) reviews together"
        case "deck_updated": return "📦 \(name(i.actor)) updated “\(data["name"]?.string ?? "")” (version \(data["version"]?.int ?? 0))"
        case "tip": return "💡 \(name(i.actor)) shared a memory trick in \(data["deck"]?.string ?? "a deck")"
        case "help_request": return "🙋 \(name(i.actor)) asked for help with \(data["words"]?.int ?? 0) words in \(data["deck"]?.string ?? "a deck")"
        default: return i.kind
        }
    }

    private func load() async {
        do {
            items = try await TogetherAPI.shared.feed(groupID)
            reachedEnd = items.count < 50
        } catch { self.error = session.handle(error) }
    }

    private func loadMore() async {
        guard !reachedEnd, let last = items.last else { return }
        do {
            let more = try await TogetherAPI.shared.feed(groupID, before: last.id)
            reachedEnd = more.count < 50
            items.append(contentsOf: more)
        } catch { self.error = session.handle(error) }
    }
}


/// The words behind one suggestion, each opening its memory tricks.
struct SuggestionWordsView: View {
    let suggestion: HelpSuggestion

    var body: some View {
        List {
            Section {
                Text(suggestion.message)
            }
            Section("Words you know well") {
                ForEach(suggestion.words) { w in
                    NavigationLink(w.label) {
                        WordTipsView(deckID: suggestion.deckId, noteGUID: w.noteGuid, label: w.label)
                    }
                }
            }
        }
        .navigationTitle("\(suggestion.person.emoji) \(suggestion.person.displayName)")
    }
}
