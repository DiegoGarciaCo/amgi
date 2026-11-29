//
//  TogetherSettingsView.swift
//  GroupsFeature
//
//  Profile, privacy, notifications, sign-out and account deletion (the App
//  Store requires deletion inside the app).
//

import AppCore
import SwiftUI
import TogetherKit
import UserNotifications

struct TogetherSettingsView: View {
    @Environment(TogetherSession.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var emoji = ""
    @State private var shareStruggles = true
    @State private var prefs = NotificationPrefs()
    @State private var reminder = Date()
    @State private var quietStart = Date()
    @State private var quietEnd = Date()
    @State private var loaded = false
    @State private var message: String?
    @State private var confirmDelete = false
    @State private var blocked: [BlockedPerson] = []

    var body: some View {
        Form {
            Section {
                TextField("Display name", text: $name)
                TextField("Emoji", text: $emoji)
                Toggle("Share word-level progress", isOn: $shareStruggles)
            } footer: {
                Text("Off by default. Your groups always see stats (streaks, reviews, how far you are). Turn this on to also show which words you know well and which you keep missing, so friends can help.")
            }
            Section("Notifications") {
                Toggle("Evening reminder if I haven't studied", isOn: bind(\.remindersEnabled))
                DatePicker("Reminder time", selection: $reminder, displayedComponents: .hourAndMinute)
                Toggle("Nudges from friends", isOn: bind(\.nudges))
                Toggle("Cheers", isOn: bind(\.cheers))
                Toggle("Friends' streaks and goals", isOn: bind(\.groupUpdates))
                Toggle("Sunday recap", isOn: bind(\.weeklyRecap))
                Toggle("Memory tricks and help requests", isOn: bind(\.tips))
            }
            Section {
                DatePicker("Quiet from", selection: $quietStart, displayedComponents: .hourAndMinute)
                DatePicker("Until", selection: $quietEnd, displayedComponents: .hourAndMinute)
            } header: { Text("Quiet hours") } footer: {
                Text("Nudges and cheers wait until quiet hours end; reminders are skipped.")
            }
            Section {
                Button("Save") { Task { await save() } }.disabled(!loaded)
                if let message { Text(message).foregroundStyle(.secondary) }
            }
            Section("Help & privacy") {
                if let m = session.meta {
                    if !m.contactEmail.isEmpty, let mail = URL(string: "mailto:\(m.contactEmail)?subject=\(AppBrand.name.addingPercentEncoding(withAllowedCharacters: .urlQueryAllowed) ?? "Study%20Together")") {
                        Link(destination: mail) { Label("Contact or report a problem", systemImage: "envelope") }
                    }
                    if let u = URL(string: m.supportUrl) { Link(destination: u) { Label("Support", systemImage: "questionmark.circle") } }
                    if let u = URL(string: m.termsUrl) { Link(destination: u) { Label("Terms & community guidelines", systemImage: "doc.text") } }
                    if let u = URL(string: m.privacyUrl) { Link(destination: u) { Label("Privacy policy", systemImage: "hand.raised") } }
                    if let u = URL(string: m.sourceUrl) { Link(destination: u) { Label("Source code (AGPL-3.0)", systemImage: "chevron.left.forwardslash.chevron.right") } }
                } else {
                    Text("Loading…").foregroundStyle(.secondary)
                }
            }
            if !blocked.isEmpty {
                Section("Blocked") {
                    ForEach(blocked) { p in
                        HStack {
                            Text("\(p.emoji) \(p.displayName)")
                            Spacer()
                            Button("Unblock") {
                                Task {
                                    try? await TogetherAPI.shared.unblock(p.userId)
                                    blocked = (try? await TogetherAPI.shared.blocked()) ?? []
                                }
                            }
                        }
                    }
                }
            }
            Section {
                Button("Sign out") { Task { await session.signOut(); dismiss() } }
                Button("Delete my account", role: .destructive) { confirmDelete = true }
            } footer: {
                Text("Deleting removes your groups data, stats and reviews from the server. Your decks on this phone are untouched.")
            }
        }
        .navigationTitle("Together")
        .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } } }
        .task { await load() }
        .confirmationDialog("Delete your Together account?", isPresented: $confirmDelete, titleVisibility: .visible) {
            Button("Delete account", role: .destructive) {
                Task {
                    do {
                        try await TogetherAPI.shared.deleteAccount()
                        await session.signOut(remote: false)
                        dismiss()
                    } catch { message = session.handle(error) }
                }
            }
        }
    }

    private func bind(_ key: WritableKeyPath<NotificationPrefs, Bool?>) -> Binding<Bool> {
        Binding(get: { prefs[keyPath: key] ?? true }, set: { prefs[keyPath: key] = $0 })
    }

    private static func date(_ hhmm: String?) -> Date {
        let parts = (hhmm ?? "20:00").split(separator: ":").compactMap { Int($0) }
        return Calendar.current.date(bySettingHour: parts.first ?? 20, minute: parts.count > 1 ? parts[1] : 0, second: 0, of: .now) ?? .now
    }

    private static func hhmm(_ d: Date) -> String {
        let c = Calendar.current.dateComponents([.hour, .minute], from: d)
        return String(format: "%02d:%02d", c.hour ?? 0, c.minute ?? 0)
    }

    private func load() async {
        do {
            async let me = TogetherAPI.shared.me()
            async let p = TogetherAPI.shared.notificationPrefs()
            let u = try await me
            session.update(u)
            name = u.displayName
            emoji = u.emoji
            shareStruggles = u.shareStruggles ?? true
            prefs = try await p
            reminder = Self.date(prefs.reminderTime)
            quietStart = Self.date(prefs.quietStart)
            quietEnd = Self.date(prefs.quietEnd)
            blocked = (try? await TogetherAPI.shared.blocked()) ?? []
            loaded = true
        } catch { message = session.handle(error) }
    }

    private func save() async {
        do {
            let u = try await TogetherAPI.shared.updateMe(.init(
                displayName: name, emoji: emoji, timezone: TimeZone.current.identifier, shareStruggles: shareStruggles
            ))
            session.update(u)
            var p = prefs
            p.reminderTime = Self.hhmm(reminder)
            p.quietStart = Self.hhmm(quietStart)
            p.quietEnd = Self.hhmm(quietEnd)
            prefs = try await TogetherAPI.shared.updateNotificationPrefs(p)
            if p.remindersEnabled != false || p.nudges != false {
                _ = try? await UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound, .badge])
            }
            message = "Saved"
        } catch { message = session.handle(error) }
    }
}
