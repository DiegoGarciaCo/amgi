//
//  TogetherSettings.swift
//  TogetherKit
//
//  Where the Together server lives and who is signed in. The server URL and
//  cached profile sit in UserDefaults; the session token sits in the keychain.
//

package import Foundation
import Security

package enum TogetherSettings {
    private static let urlKey = "together.serverURL"
    private static let rolloverKey = "together.rolloverHour"
    private static let userKey = "together.user"
    private static let keychainService = "together.session"
    private static let keychainAccount = "token"

    /// Info.plist `TogetherAPIURL` is the default; Settings can override it.
    package static var serverURL: URL? {
        get {
            let s = UserDefaults.standard.string(forKey: urlKey)
                ?? (Bundle.main.object(forInfoDictionaryKey: "TogetherAPIURL") as? String)
            guard var s, !s.isEmpty else { return nil }
            if !s.hasSuffix("/") { s += "/" }
            return URL(string: s)
        }
        set { UserDefaults.standard.set(newValue?.absoluteString, forKey: urlKey) }
    }

    /// Anki's "next day starts at" hour, mirrored from the server profile.
    package static var rolloverHour: Int {
        get { UserDefaults.standard.object(forKey: rolloverKey) as? Int ?? 4 }
        set { UserDefaults.standard.set(newValue, forKey: rolloverKey) }
    }

    package static var user: TogetherUser? {
        get {
            guard let data = UserDefaults.standard.data(forKey: userKey) else { return nil }
            return try? JSONDecoder().decode(TogetherUser.self, from: data)
        }
        set {
            UserDefaults.standard.set(newValue.flatMap { try? JSONEncoder().encode($0) }, forKey: userKey)
            if let hour = newValue?.dayRolloverHour { rolloverHour = hour }
        }
    }

    package static var isSignedIn: Bool { token != nil }

    package static var token: String? {
        get {
            var query = baseQuery
            query[kSecReturnData as String] = true
            query[kSecMatchLimit as String] = kSecMatchLimitOne
            var out: CFTypeRef?
            guard SecItemCopyMatching(query as CFDictionary, &out) == errSecSuccess,
                  let data = out as? Data else { return nil }
            return String(data: data, encoding: .utf8)
        }
        set {
            SecItemDelete(baseQuery as CFDictionary)
            guard let newValue else {
                user = nil
                return
            }
            var add = baseQuery
            add[kSecValueData as String] = Data(newValue.utf8)
            add[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlock
            SecItemAdd(add as CFDictionary, nil)
        }
    }

    private static var baseQuery: [String: Any] {
        [kSecClass as String: kSecClassGenericPassword,
         kSecAttrService as String: keychainService,
         kSecAttrAccount as String: keychainAccount]
    }

    /// The study day `date` falls in, honoring the rollover hour (YYYY-MM-DD).
    package static func studyDay(for date: Date = .now, rollover: Int? = nil) -> String {
        let shifted = date.addingTimeInterval(-Double((rollover ?? rolloverHour) * 3600))
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = .current
        let c = cal.dateComponents([.year, .month, .day], from: shifted)
        return String(format: "%04d-%02d-%02d", c.year ?? 0, c.month ?? 0, c.day ?? 0)
    }
}
