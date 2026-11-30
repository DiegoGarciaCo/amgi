//
//  GroupsRootView.swift
//  GroupsFeature
//
//  The Groups tab: sign in to Together, then your study groups.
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
        Group {
            if session.isSignedIn {
                GroupsListView()
            } else {
                TogetherSignInView()
            }
        }
        .environment(session)
    }
}

struct TogetherSignInView: View {
    @Environment(TogetherSession.self) private var session
    @State private var serverURL = TogetherSettings.serverURL?.absoluteString ?? ""
    @State private var displayName = ""
    @State private var devKey = ""
    @State private var error: String?
    @State private var busy = false

    var body: some View {
        Form {
            Section {
                VStack(alignment: .leading, spacing: 8) {
                    Text("Study together").font(.title2.bold())
                    Text("Join friends studying the same decks: see each other's progress, keep a group streak, and help with the words someone keeps missing.")
                        .foregroundStyle(.secondary)
                }
                .padding(.vertical, 4)
            }
            Section("Server") {
                TextField("https://api.example.com", text: $serverURL)
                    .keyboardType(.URL)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .onSubmit(saveURL)
            }
            Section("Your name in groups") {
                TextField("Display name", text: $displayName)
            }
            Section {
                SignInWithAppleButton(.signIn) { request in
                    saveURL()
                    request.requestedScopes = [.fullName]
                } onCompletion: { result in
                    Task { await complete(result) }
                }
                .signInWithAppleButtonStyle(.black)
                .frame(height: 48)
                .disabled(busy || serverURL.isEmpty)
            } footer: {
                Text("Your decks stay on your phone. Groups only see study stats, and the words you're struggling with in shared decks (you can turn that off).")
            }
            #if DEBUG
            Section("Simulator sign-in (server needs AUTH_DEV_ENABLED)") {
                TextField("Dev key", text: $devKey).textInputAutocapitalization(.never)
                Button("Sign in with dev key") { Task { await devSignIn() } }
                    .disabled(busy || devKey.isEmpty || serverURL.isEmpty)
            }
            #endif
            if let error {
                Section { Text(error).foregroundStyle(.red) }
            }
        }
        .navigationTitle("Groups")
    }

    private func saveURL() {
        let trimmed = serverURL.trimmingCharacters(in: .whitespaces)
        TogetherSettings.serverURL = trimmed.isEmpty ? nil : URL(string: trimmed)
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
                await session.signedIn(try await TogetherAPI.shared.signInWithApple(identityToken: token, displayName: name))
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
            await session.signedIn(try await TogetherAPI.shared.signInDev(key: devKey, displayName: displayName.isEmpty ? devKey : displayName))
        } catch {
            self.error = error.localizedDescription
        }
    }
}
