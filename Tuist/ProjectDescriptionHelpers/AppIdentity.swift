import ProjectDescription

/// Bundle identifiers for this fork. Change `prefix` once to rebrand every target;
/// it must be unique to your Apple Developer account. The app group in
/// `AmgiApp/*.entitlements` and `AppCore/AppGroup.swift` must match `appGroup`.
public enum AppIdentity {
    public static let prefix = "com.diegogarciaco.together"
    public static let app = "\(prefix).app"
    public static let appGroup = "group.\(prefix)"

    public static func id(_ suffix: String) -> String { "\(prefix).\(suffix)" }
}
