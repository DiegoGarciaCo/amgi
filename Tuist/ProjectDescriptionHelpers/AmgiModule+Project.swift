import Foundation
import ProjectDescription

extension AmgiModule {
    /// Build without App Groups, Sign in with Apple, Push and Enhanced Security,
    /// so a free Apple ID can install the app on a device:
    /// `AMGI_FREE_TIER=1 tuist generate --path AmgiApp --no-open`.
    public static let freeTier: Bool = {
        let raw = ProcessInfo.processInfo.environment["AMGI_FREE_TIER"]?.lowercased() ?? ""
        return ["1", "true", "yes", "on"].contains(raw)
    }()

    public static let settings: Settings = {
        var base: SettingsDictionary = [
            "SWIFT_VERSION": "6.0",
            "MARKETING_VERSION": "0.3.0",
            "CURRENT_PROJECT_VERSION": "8",
            "SWIFT_STRICT_CONCURRENCY": "complete",
            // Keep async function mangling consistent between the app and local modules.
            "OTHER_SWIFT_FLAGS": "$(inherited) -enable-upcoming-feature NonisolatedNonsendingByDefault",
            // swift-dependencies conformances (e.g. DeckClient+Live.swift) live in
            // separate object files of static frameworks; without -all_load the
            // linker drops them and @Dependency falls back to Unimplemented.
            "OTHER_LDFLAGS": "$(inherited) -all_load",
            "ENABLE_USER_SCRIPT_SANDBOXING": "YES",
            // Enhanced Security needs restricted hardened-process entitlements,
            // which a free Apple ID cannot provision.
            "ENABLE_ENHANCED_SECURITY": freeTier ? "NO" : "YES",
            // The Rust XCFramework has no arm64e slice, including on watchOS.
            "ENABLE_POINTER_AUTHENTICATION": "NO",
            "LOCALIZED_STRING_SWIFTUI_SUPPORT": "YES",
            "STRING_CATALOG_GENERATE_SYMBOLS": "YES",
            // Keep CAS caching on; the libcxxshim warning is cosmetic (agents/known-issues.md).
            "COMPILATION_CACHE_ENABLE_CACHING": "YES",
        ]
        if freeTier {
            base["SWIFT_ACTIVE_COMPILATION_CONDITIONS"] = "$(inherited) AMGI_FREE_TIER"
        }
        return .settings(
            base: base,
            debug: ["EAGER_LINKING": "YES"],
            release: [
                "GCC_OPTIMIZATION_LEVEL": "s",
                "ONLY_ACTIVE_ARCH": "NO",
                "ENABLE_TESTABILITY": "NO",
            ]
        )
    }()

    public static func project(_ name: String, targets: [Target]) -> Project {
        Project(
            name: name,
            options: .options(
                automaticSchemesOptions: .disabled,
                disableSynthesizedResourceAccessors: true
            ),
            settings: settings,
            targets: targets,
            resourceSynthesizers: []
        )
    }
}
