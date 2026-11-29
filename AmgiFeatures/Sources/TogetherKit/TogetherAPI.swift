//
//  TogetherAPI.swift
//  TogetherKit
//
//  HTTP client for the Together API. Stateless apart from the server URL and
//  the session token, both read from `TogetherSettings` on every call so a
//  sign-in or a server change takes effect immediately.
//

package import Foundation

package struct TogetherError: LocalizedError, Sendable {
    package var status: Int
    package var message: String
    package var errorDescription: String? { message }

    package var isUnauthorized: Bool { status == 401 }
}

package struct TogetherAPI: Sendable {
    package static let shared = TogetherAPI()

    private let session: URLSession

    package init(session: URLSession = .shared) {
        self.session = session
    }

    // Computed, not stored: keeps the statics trivially concurrency-safe.
    private static var decoder: JSONDecoder {
        let d = JSONDecoder()
        d.keyDecodingStrategy = .convertFromSnakeCase
        d.dateDecodingStrategy = .custom { decoder in
            let s = try decoder.singleValueContainer().decode(String.self)
            if let date = TogetherAPI.parseDate(s) { return date }
            throw DecodingError.dataCorrupted(.init(codingPath: decoder.codingPath, debugDescription: "bad date \(s)"))
        }
        return d
    }

    private static var encoder: JSONEncoder {
        let e = JSONEncoder()
        e.keyEncodingStrategy = .convertToSnakeCase
        e.dateEncodingStrategy = .iso8601
        return e
    }

    /// Go sends RFC 3339 with up to nanoseconds ("…T11:25:50.062439-06:00");
    /// ISO8601DateFormatter wants at most milliseconds, so trim the fraction.
    static func parseDate(_ s: String) -> Date? {
        let plain = ISO8601DateFormatter()
        if let d = plain.date(from: s) { return d }
        guard let dot = s.firstIndex(of: ".") else { return nil }
        let afterDot = s[s.index(after: dot)...]
        let digits = afterDot.prefix { $0.isNumber }
        let rest = afterDot.dropFirst(digits.count)
        let millis = String(digits.prefix(3)).padding(toLength: 3, withPad: "0", startingAt: 0)
        let trimmed = String(s[..<dot]) + "." + millis + String(rest)
        let frac = ISO8601DateFormatter()
        frac.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return frac.date(from: trimmed)
    }

    private struct ErrorBody: Decodable { var error: String }
    private struct Empty: Codable {}

    private func request(_ method: String, _ path: String, body: Data? = nil, contentType: String = "application/json") throws -> URLRequest {
        guard let base = TogetherSettings.serverURL, let url = URL(string: path, relativeTo: base) else {
            throw TogetherError(status: 0, message: "Set the Together server address in Settings first.")
        }
        var req = URLRequest(url: url)
        req.httpMethod = method
        req.timeoutInterval = 30
        if let token = TogetherSettings.token {
            req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        }
        if let body {
            req.httpBody = body
            req.setValue(contentType, forHTTPHeaderField: "Content-Type")
        }
        return req
    }

    private func send<Out: Decodable>(_ req: URLRequest, as _: Out.Type = Out.self) async throws -> Out {
        let (data, response) = try await session.data(for: req)
        let status = (response as? HTTPURLResponse)?.statusCode ?? 0
        guard (200..<300).contains(status) else {
            let msg = (try? Self.decoder.decode(ErrorBody.self, from: data))?.error ?? "Server error (\(status))"
            if status == 401 { TogetherSettings.token = nil }
            throw TogetherError(status: status, message: msg)
        }
        if Out.self == Empty.self || data.isEmpty {
            return try Self.decoder.decode(Out.self, from: Data("{}".utf8))
        }
        return try Self.decoder.decode(Out.self, from: data)
    }

    private func call<Out: Decodable>(_ method: String, _ path: String, _ out: Out.Type = Out.self) async throws -> Out {
        try await send(request(method, path), as: out)
    }

    private func call<In: Encodable, Out: Decodable>(_ method: String, _ path: String, json: In, _ out: Out.Type = Out.self) async throws -> Out {
        try await send(request(method, path, body: Self.encoder.encode(json)), as: out)
    }

    private func callNoContent(_ method: String, _ path: String) async throws {
        _ = try await call(method, path, Empty.self)
    }

    private func callNoContent<In: Encodable>(_ method: String, _ path: String, json: In) async throws {
        _ = try await call(method, path, json: json, Empty.self)
    }

    // MARK: - Sign in

    private struct SignInBody: Encodable {
        var identityToken: String?
        var devKey: String?
        var deviceName: String
        var displayName: String?
        var timezone: String
        var acceptTerms: Bool
        var accessCode: String?
    }

    /// Public: the sign-in screen reads it before anyone has an account.
    package func meta() async throws -> ServerMeta { try await call("GET", "v1/meta") }

    package func signInWithApple(identityToken: String, displayName: String?, acceptTerms: Bool, accessCode: String?) async throws -> SignInResponse {
        try await call("POST", "v1/auth/apple", json: SignInBody(
            identityToken: identityToken, devKey: nil, deviceName: Self.deviceName,
            displayName: displayName, timezone: TimeZone.current.identifier,
            acceptTerms: acceptTerms, accessCode: accessCode
        ))
    }

    /// Only works against a server with AUTH_DEV_ENABLED (simulator testing).
    package func signInDev(key: String, displayName: String, acceptTerms: Bool, accessCode: String?) async throws -> SignInResponse {
        try await call("POST", "v1/auth/dev", json: SignInBody(
            identityToken: nil, devKey: key, deviceName: Self.deviceName,
            displayName: displayName, timezone: TimeZone.current.identifier,
            acceptTerms: acceptTerms, accessCode: accessCode
        ))
    }

    package func acceptTerms() async throws -> TogetherUser { try await call("POST", "v1/me/accept-terms") }

    private static var deviceName: String { ProcessInfo.processInfo.hostName }

    package func signOut() async throws { try await callNoContent("POST", "v1/auth/signout") }

    // MARK: - Me

    package func me() async throws -> TogetherUser { try await call("GET", "v1/me") }

    package struct ProfilePatch: Encodable, Sendable {
        package var displayName: String?
        package var emoji: String?
        package var timezone: String?
        package var shareStruggles: Bool?
        package init(displayName: String? = nil, emoji: String? = nil, timezone: String? = nil, shareStruggles: Bool? = nil) {
            self.displayName = displayName; self.emoji = emoji; self.timezone = timezone; self.shareStruggles = shareStruggles
        }
    }

    package func updateMe(_ patch: ProfilePatch) async throws -> TogetherUser {
        try await call("PATCH", "v1/me", json: patch)
    }

    package func deleteAccount() async throws { try await callNoContent("DELETE", "v1/me") }

    package func myStats() async throws -> MyStats { try await call("GET", "v1/me/stats?days=30") }

    package func notificationPrefs() async throws -> NotificationPrefs { try await call("GET", "v1/me/notifications") }

    package func updateNotificationPrefs(_ p: NotificationPrefs) async throws -> NotificationPrefs {
        try await call("PATCH", "v1/me/notifications", json: p)
    }

    private struct DeviceBody: Encodable { var token: String; var environment: String }

    package func registerDevice(token: String, sandbox: Bool) async throws {
        try await callNoContent("PUT", "v1/me/devices", json: DeviceBody(token: token, environment: sandbox ? "sandbox" : "production"))
    }

    // MARK: - Groups

    private struct GroupsList: Decodable { var groups: [GroupSummaryRow] }
    private struct NameBody: Encodable { var name: String; var emoji: String? }
    private struct CodeBody: Encodable { var code: String }

    package func groups() async throws -> [GroupSummaryRow] { try await call("GET", "v1/groups", GroupsList.self).groups }

    package func createGroup(name: String, emoji: String?) async throws -> GroupDetail {
        try await call("POST", "v1/groups", json: NameBody(name: name, emoji: emoji))
    }

    package func joinGroup(code: String) async throws -> GroupDetail {
        try await call("POST", "v1/groups/join", json: CodeBody(code: code))
    }

    package func group(_ id: UUID) async throws -> GroupDetail { try await call("GET", "v1/groups/\(id)") }

    package func leaveGroup(_ id: UUID) async throws { try await callNoContent("POST", "v1/groups/\(id)/leave") }

    package func removeMember(group: UUID, user: UUID) async throws {
        try await callNoContent("DELETE", "v1/groups/\(group)/members/\(user)")
    }

    private struct InviteCode: Decodable { var inviteCode: String }

    package func rotateInvite(_ id: UUID) async throws -> String {
        try await call("POST", "v1/groups/\(id)/invite/rotate", InviteCode.self).inviteCode
    }

    package func leaderboard(_ id: UUID, period: LeaderboardPeriod, metric: LeaderboardMetric) async throws -> Leaderboard {
        try await call("GET", "v1/groups/\(id)/leaderboard?period=\(period.rawValue)&metric=\(metric.rawValue)")
    }

    package func today(_ id: UUID) async throws -> GroupToday { try await call("GET", "v1/groups/\(id)/summary") }

    private struct GoalBody: Encodable { var weeklyReviews: Int? }

    package func setGoal(_ id: UUID, weeklyReviews: Int?) async throws -> GroupToday {
        try await call("PUT", "v1/groups/\(id)/goal", json: GoalBody(weeklyReviews: weeklyReviews))
    }

    private struct FeedPage: Decodable { var items: [FeedItem] }

    package func feed(_ id: UUID, before: Int64? = nil) async throws -> [FeedItem] {
        let q = before.map { "&before=\($0)" } ?? ""
        return try await call("GET", "v1/groups/\(id)/feed?limit=50\(q)", FeedPage.self).items
    }

    package func nudge(group: UUID, user: UUID) async throws {
        try await callNoContent("POST", "v1/groups/\(group)/members/\(user)/nudge")
    }

    private struct CheerBody: Encodable { var emoji: String }

    package func cheer(group: UUID, user: UUID, emoji: CheerEmoji) async throws {
        try await callNoContent("POST", "v1/groups/\(group)/members/\(user)/cheer", json: CheerBody(emoji: emoji.rawValue))
    }

    // MARK: - Decks

    private struct DeckList: Decodable { var decks: [GroupDeck] }
    private struct DeckBody: Encodable { var name: String; var description: String }
    private struct NotesBody: Encodable { var notes: [DeckNote] }
    private struct Words<W: Decodable>: Decodable { var words: [W]; var hidden: Bool? }

    package func decks(group: UUID) async throws -> [GroupDeck] {
        try await call("GET", "v1/groups/\(group)/decks", DeckList.self).decks
    }

    package func createDeck(group: UUID, name: String, description: String) async throws -> GroupDeck {
        try await call("POST", "v1/groups/\(group)/decks", json: DeckBody(name: name, description: description))
    }

    package func deck(_ id: UUID) async throws -> GroupDeckDetail { try await call("GET", "v1/group-decks/\(id)") }

    package func setDeckNotes(_ id: UUID, notes: [DeckNote]) async throws -> GroupDeck {
        try await call("PUT", "v1/group-decks/\(id)/notes", json: NotesBody(notes: notes))
    }

    /// Uploads an .apkg from disk (streamed, so big decks with audio are fine).
    package func uploadPackage(_ id: UUID, file: URL) async throws -> GroupDeck {
        var req = try request("PUT", "v1/group-decks/\(id)/package")
        req.setValue("application/octet-stream", forHTTPHeaderField: "Content-Type")
        req.timeoutInterval = 30 * 60
        let (data, response) = try await session.upload(for: req, fromFile: file)
        let status = (response as? HTTPURLResponse)?.statusCode ?? 0
        guard (200..<300).contains(status) else {
            let msg = (try? Self.decoder.decode(ErrorBody.self, from: data))?.error ?? "Upload failed (\(status))"
            throw TogetherError(status: status, message: msg)
        }
        return try Self.decoder.decode(GroupDeck.self, from: data)
    }

    /// Downloads the deck's .apkg into a temporary file named after the deck.
    package func downloadPackage(_ id: UUID, name: String) async throws -> URL {
        var req = try request("GET", "v1/group-decks/\(id)/package")
        req.timeoutInterval = 30 * 60
        let (tmp, response) = try await session.download(for: req)
        let status = (response as? HTTPURLResponse)?.statusCode ?? 0
        guard (200..<300).contains(status) else {
            throw TogetherError(status: status, message: status == 404 ? "Nobody has uploaded this deck's file yet." : "Download failed (\(status))")
        }
        let safe = name.replacingOccurrences(of: "/", with: "-")
        let dest = FileManager.default.temporaryDirectory.appendingPathComponent("\(safe).apkg")
        try? FileManager.default.removeItem(at: dest)
        try FileManager.default.moveItem(at: tmp, to: dest)
        return dest
    }

    package func hardWords(deck: UUID, days: Int = 14) async throws -> [HardWord] {
        try await call("GET", "v1/group-decks/\(deck)/hard-words?days=\(days)", Words<HardWord>.self).words
    }

    package func struggles(deck: UUID, user: UUID) async throws -> (words: [Struggle], hidden: Bool) {
        let w = try await call("GET", "v1/group-decks/\(deck)/members/\(user)/struggling", Words<Struggle>.self)
        return (w.words, w.hidden ?? false)
    }

    // MARK: - Phase 5: pace, updates, tips, help, blocks

    private struct TargetBody: Encodable { var targetDate: String? }
    private struct VersionBody: Encodable { var version: Int }
    private struct TipBody: Encodable { var noteGuid: String; var body: String }
    private struct HelpfulBody: Encodable { var helpful: Bool }
    private struct Helpful: Decodable { var helpful: Int }
    private struct ReasonBody: Encodable { var reason: String }
    private struct Hidden: Decodable { var hidden: Bool }
    private struct AskBody: Encodable { var noteGuids: [String]; var message: String }
    private struct TipList: Decodable { var tips: [MemoryTip] }
    private struct HelpList: Decodable { var requests: [HelpRequest] }
    private struct SuggestionList: Decodable { var suggestions: [HelpSuggestion] }
    private struct BlockList: Decodable { var blocked: [BlockedPerson] }

    /// nil clears the group's "finish by" date. Encodes an explicit null so the server clears it.
    package func setTarget(_ deck: UUID, date: Date?) async throws -> GroupDeckDetail {
        let body: Data = date.map { Data("{\"target_date\":\"\(TogetherDay.string($0))\"}".utf8) } ?? Data("{\"target_date\":null}".utf8)
        return try await send(request("PUT", "v1/group-decks/\(deck)/target", body: body))
    }

    package func markInstalled(_ deck: UUID, version: Int) async throws {
        try await callNoContent("PUT", "v1/group-decks/\(deck)/installed", json: VersionBody(version: version))
    }

    private static func query(_ s: String) -> String {
        var allowed = CharacterSet.urlQueryAllowed
        allowed.remove(charactersIn: "&=+#?/")
        return s.addingPercentEncoding(withAllowedCharacters: allowed) ?? s
    }

    package func tips(deck: UUID, guid: String) async throws -> [MemoryTip] {
        try await call("GET", "v1/group-decks/\(deck)/tips?guid=\(Self.query(guid))", TipList.self).tips
    }

    package func saveTip(deck: UUID, guid: String, body: String) async throws -> MemoryTip {
        try await call("PUT", "v1/group-decks/\(deck)/tips", json: TipBody(noteGuid: guid, body: body))
    }

    package func deleteTip(_ id: UUID) async throws { try await callNoContent("DELETE", "v1/tips/\(id)") }

    package func setHelpful(_ id: UUID, _ on: Bool) async throws -> Int {
        try await call("PUT", "v1/tips/\(id)/helpful", json: HelpfulBody(helpful: on), Helpful.self).helpful
    }

    package func report(tip id: UUID, reason: String) async throws -> Bool {
        try await call("POST", "v1/tips/\(id)/report", json: ReasonBody(reason: reason), Hidden.self).hidden
    }

    /// Empty guids = "my current struggles".
    package func askForHelp(deck: UUID, guids: [String] = [], message: String) async throws -> HelpRequest {
        try await call("POST", "v1/group-decks/\(deck)/help", json: AskBody(noteGuids: guids, message: message))
    }

    package func openHelp(deck: UUID) async throws -> [HelpRequest] {
        try await call("GET", "v1/group-decks/\(deck)/help", HelpList.self).requests
    }

    package func resolveHelp(_ id: UUID) async throws { try await callNoContent("POST", "v1/help/\(id)/resolve") }

    package func suggestions(group: UUID) async throws -> [HelpSuggestion] {
        try await call("GET", "v1/groups/\(group)/suggestions", SuggestionList.self).suggestions
    }

    package func blocked() async throws -> [BlockedPerson] { try await call("GET", "v1/me/blocks", BlockList.self).blocked }

    package func block(_ user: UUID) async throws { try await callNoContent("PUT", "v1/blocks/\(user)") }

    package func unblock(_ user: UUID) async throws { try await callNoContent("DELETE", "v1/blocks/\(user)") }

    // MARK: - Reviews

    package func upload(_ batch: ReviewBatch) async throws -> ReviewUploadResult {
        try await call("POST", "v1/reviews", json: batch)
    }
}
