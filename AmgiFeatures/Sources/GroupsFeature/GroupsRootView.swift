//
//  GroupsRootView.swift
//  GroupsFeature
//
//  The Groups tab: sign in to Together (agreeing to the terms, with the
//  church's access code when the server asks for one), then your groups.
//

import AuthenticationServices
import Observation
package import SwiftUI
package import TogetherKit

/// Signed-in state shared by the Groups screens.
@MainActor @Observable
package final class TogetherSession {
    package static let shared = TogetherSession()

    package private(set) var user: TogetherUser? = TogetherSettings.user
    package var isSignedIn: Bool { user != nil && TogetherSettings.isSignedIn }
    /// Who runs the server and where its policies live (loaded from /v1/meta).
    package private(set) var meta: ServerMeta?

    /// Set by the push delegate; registered once signed in.
    package var pendingDeviceToken: (token: String, sandbox: Bool)?

    package func signedIn(_ r: SignInResponse) async {
        TogetherSettings.token = r.token
        TogetherSettings.user = r.user
        user = r.user
        await registerDeviceIfNeeded()
    }

    package func update(_ u: TogetherUser) {
        TogetherSettings.user = u
        user = u
    }

    package func loadMeta() async {
        if let m = try? await TogetherAPI.shared.meta() { meta = m }
    }

    package func signOut(remote: Bool = true) async {
        if remote { try? await TogetherAPI.shared.signOut() }
        await ReviewOutbox.shared.clear()
        TogetherSettings.token = nil
        user = nil
    }

    /// 401 anywhere means the session is gone.
    package func handle(_ error: any Error) -> String {
        if let e = error as? TogetherError, e.isUnauthorized {
            TogetherSettings.token = nil
            user = nil
        }
        return error.localizedDescription
    }

    package func registerDeviceIfNeeded() async {
        guard isSignedIn, let d = pendingDeviceToken else { return }
        do {
            try await TogetherAPI.shared.registerDevice(token: d.token, sandbox: d.sandbox)
        } catch {
            _ = handle(error)
        }
    }
}

package struct GroupsRootView: View {
    @State private var session = TogetherSession.shared

    package init() {}

    package var body: some View {
        // The session goes on the stack, not its root: pushed destinations are
        // children of the NavigationStack and would not see it otherwise.
        NavigationStack {
            if !session.isSignedIn {
                TogetherSignInView()
            } else if session.user?.termsAccepted == false {
                AcceptTermsView()
            } else {
                GroupsListView()
            }
        }
        .environment(session)
        .task {
            await session.loadMeta()
            // Accounts from before the terms existed: refresh to learn whether they agreed yet.
            if session.isSignedIn, let me = try? await TogetherAPI.shared.me() { session.update(me) }
        }
    }
}

/// Links to the server's policy pages (nothing until /v1/meta loads).
struct PolicyLinks: View {
    @Environment(TogetherSession.self) private var session

    var body: some View {
        HStack(spacing: 16) {
            if let m = session.meta, let terms = URL(string: m.termsUrl), let privacy = URL(string: m.privacyUrl) {
                Link("Terms & guidelines", destination: terms)
                Link("Privacy policy", destination: privacy)
            }
        }
        .font(.footnote)
    }
}

struct TogetherSignInView: View {
    @Environment(TogetherSession.self) private var session
    @State private var serverURL = TogetherSettings.serverURL?.absoluteString ?? ""
    @State private var displayName = ""
    @State private var accessCode = ""
    @State private var agreed = false
    @State private var devKey = ""
    @State private var error: String?
    @State private var busy = false

    private var serverBuiltIn: Bool { TogetherSettings.bundledServerURL != nil }
    private var codeRequired: Bool { session.meta?.accessCodeRequired ?? false }
    private var ready: Bool {
        !busy && agreed && !serverURL.isEmpty && (!codeRequired || !accessCode.trimmingCharacters(in: .whitespaces).isEmpty)
    }

    var body: some View {
        Form {
            Section {
                VStack(alignment: .leading, spacing: 8) {
                    Text("Study together").font(.title2.bold())
                    Text("Join your group studying the same decks: see each other's progress, keep a group streak, and help with the words someone keeps missing.")
                        .foregroundStyle(.secondary)
                    if let org = session.meta?.orgName, !org.isEmpty {
                        Text("Run by \(org)").font(.footnote).foregroundStyle(.secondary)
                    }
                }
                .padding(.vertical, 4)
            }
            if !serverBuiltIn {
                Section("Server") {
                    TextField("https://api.example.org", text: $serverURL)
                        .keyboardType(.URL)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .onSubmit { saveURL(); Task { await session.loadMeta() } }
                }
            }
            Section("Your name in groups") {
                TextField("Display name", text: $displayName)
            }
            if codeRequired {
                Section {
                    TextField("Access code", text: $accessCode)
                        .textInputAutocapitalization(.characters)
                        .autocorrectionDisabled()
                } header: {
                    Text("Access code")
                } footer: {
                    Text("Your group leader has it. You only need it the first time.")
                }
            }
            Section {
                Toggle(isOn: $agreed) {
                    Text("I agree to the terms and community guidelines, including no tolerance for objectionable content or abusive behavior.")
                        .font(.callout)
                }
                PolicyLinks()
            }
            Section {
                #if AMGI_FREE_TIER
                TextField("Dev key", text: $devKey)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                Button("Sign in") { Task { await devSignIn() } }
                    .disabled(!ready || devKey.isEmpty)
                #else
                SignInWithAppleButton(.signIn) { request in
                    saveURL()
                    request.requestedScopes = [.fullName]
                } onCompletion: { result in
                    Task { await complete(result) }
                }
                .signInWithAppleButtonStyle(.black)
                .frame(height: 48)
                .disabled(!ready)
                .opacity(ready ? 1 : 0.5)
                #endif
            } footer: {
                #if AMGI_FREE_TIER
                Text("This build was made with a free Apple ID, so Sign in with Apple and push are off. Enter the dev key your server allows (AUTH_DEV_ENABLED=true). Your decks stay on your phone; groups see your study stats only.")
                #else
                Text("Your decks stay on your phone. Groups see your study stats only. Sharing which words you know and miss is off until you turn it on.")
                #endif
            }
            #if DEBUG && !AMGI_FREE_TIER
            Section("Simulator sign-in (server needs AUTH_DEV_ENABLED)") {
                TextField("Dev key", text: $devKey).textInputAutocapitalization(.never)
                Button("Sign in with dev key") { Task { await devSignIn() } }
                    .disabled(!ready || devKey.isEmpty)
            }
            #endif
            if let error {
                Section { Text(error).foregroundStyle(.red) }
            }
        }
        .navigationTitle("Groups")
        .task {
            if serverURL.isEmpty, let built = TogetherSettings.bundledServerURL { serverURL = built }
            await session.loadMeta()
        }
    }

    private func saveURL() {
        guard !serverBuiltIn else { return }
        let trimmed = serverURL.trimmingCharacters(in: .whitespaces)
        TogetherSettings.serverURL = trimmed.isEmpty ? nil : URL(string: trimmed)
    }

    private var code: String? {
        let c = accessCode.trimmingCharacters(in: .whitespaces)
        return c.isEmpty ? nil : c
    }

    private func complete(_ result: Result<ASAuthorization, any Error>) async {
        switch result {
        case .failure(let e):
            if (e as? ASAuthorizationError)?.code != .canceled { error = e.localizedDescription }
        case .success(let auth):
            guard let cred = auth.credential as? ASAuthorizationAppleIDCredential,
                  let data = cred.identityToken, let token = String(data: data, encoding: .utf8) else {
                error = "Apple didn't return an identity token."
                return
            }
            let appleName = [cred.fullName?.givenName, cred.fullName?.familyName].compactMap { $0 }.joined(separator: " ")
            let name = displayName.isEmpty ? (appleName.isEmpty ? nil : appleName) : displayName
            busy = true
            defer { busy = false }
            do {
                await session.signedIn(try await TogetherAPI.shared.signInWithApple(
                    identityToken: token, displayName: name, acceptTerms: agreed, accessCode: code))
            } catch {
                self.error = error.localizedDescription
            }
        }
    }

    private func devSignIn() async {
        saveURL()
        busy = true
        defer { busy = false }
        do {
            await session.signedIn(try await TogetherAPI.shared.signInDev(
                key: devKey, displayName: displayName.isEmpty ? devKey : displayName, acceptTerms: agreed, accessCode: code))
        } catch {
            self.error = error.localizedDescription
        }
    }
}

/// For accounts created before the terms existed: agree once to keep using groups.
struct AcceptTermsView: View {
    @Environment(TogetherSession.self) private var session
    @State private var error: String?
    @State private var busy = false

    var body: some View {
        Form {
            Section {
                VStack(alignment: .leading, spacing: 8) {
                    Text("Community guidelines").font(.title2.bold())
                    Text("Groups have memory tricks and help requests. To keep them kind for everyone, please agree to the terms and community guidelines. There's no tolerance for objectionable content or abusive behavior; anyone can report or block, and reports are handled within 24 hours.")
                        .foregroundStyle(.secondary)
                }
                .padding(.vertical, 4)
                PolicyLinks()
            }
            Section {
                Button(busy ? "Saving…" : "I agree") {
                    Task {
                        busy = true
                        defer { busy = false }
                        do { session.update(try await TogetherAPI.shared.acceptTerms()) } catch { self.error = session.handle(error) }
                    }
                }
                .disabled(busy)
                Button("Sign out", role: .destructive) { Task { await session.signOut() } }
            }
            if let error { Section { Text(error).foregroundStyle(.red) } }
        }
        .navigationTitle("Groups")
    }
}
