import Foundation
import ProjectDescription

/// Bundle identifiers for this fork. Change `prefix` once to rebrand every target;
/// it must be unique to your Apple Developer account. The app group in
/// `AmgiApp/*.entitlements` and `AppCore/AppGroup.swift` must match `appGroup`.
public enum AppIdentity {
    /// Override for a local build whose Apple team does not own the default
    /// identifier: `AMGI_BUNDLE_PREFIX=com.yourname.amgi tuist generate ...`.
    /// The App Group strings in the entitlements and the two AppGroup.swift
    /// copies must be changed by hand when the prefix changes for a paid build.
    public static let prefix: String = {
        let raw = ProcessInfo.processInfo.environment["AMGI_BUNDLE_PREFIX"]?
            .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        return raw.isEmpty ? "com.diegogarciaco.together" : raw
    }()

    /// The name under the icon and on the App Store listing. Change it here only:
    /// Info.plist reads it through $(APP_DISPLAY_NAME), and the app shows it via AppBrand.
    public static let displayName = "Study Together"

    /// The church's Together server (the Cloudflare Tunnel hostname, e.g.
    /// "https://api.yourchurch.org"). Set it before archiving for the App Store so members
    /// (and App Review) never type it. Empty = the sign-in screen asks for it.
    public static let togetherAPIURL = ""
    public static let app = "\(prefix).app"
    public static let appGroup = "group.\(prefix)"

    public static func id(_ suffix: String) -> String { "\(prefix).\(suffix)" }
}
