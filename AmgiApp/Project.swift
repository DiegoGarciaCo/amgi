import ProjectDescription
import ProjectDescriptionHelpers

// Keep these flags on both the app and its hosted tests: Swift's dependency
// scanner needs the C++ flag as well as the build setting for CHoshiDicts.
let cxxSettings: SettingsDictionary = [
    "SWIFT_CXX_INTEROPERABILITY_MODE": "default",
    "CLANG_CXX_LANGUAGE_STANDARD": "c++20",
    "CLANG_CXX_LIBRARY": "libc++",
    "OTHER_SWIFT_FLAGS": "$(inherited) -cxx-interoperability-mode=default",
]

// Free Apple IDs cannot provision App Groups, Sign in with Apple, Push or
// Enhanced Security. The free entitlements are empty; AMGI_FREE_TIER also
// removes those capabilities from the generated project.
let appEntitlements = AmgiModule.freeTier ? "AmgiApp-Free.entitlements" : "AmgiApp.entitlements"
let widgetEntitlements = AmgiModule.freeTier ? "AmgiWidget-Free.entitlements" : "AmgiWidget.entitlements"

let project = Project(
    name: "AmgiApp",
    options: .options(
        automaticSchemesOptions: .disabled,
        disableSynthesizedResourceAccessors: true
    ),
    settings: AmgiModule.settings,
    targets: [
        .target(
            name: "AmgiApp",
            destinations: .iOS,
            product: .app,
            bundleId: AppIdentity.app,
            deploymentTargets: .iOS("18.0"),
            infoPlist: .file(path: "Info.plist"),
            sources: [.glob("Sources/**", excluding: ["Sources/Widgets/**", "Sources/Watch/**"])],
            resources: [
                "Resources/Assets.xcassets",
                "Resources/AppIcons/**",
                "Resources/PrivacyInfo.xcprivacy",
                .folderReference(path: "Resources/mathjax"),
                .folderReference(path: "Resources/Review"),
                .folderReference(path: "Resources/Fonts"),
                .folderReference(path: "Resources/EPUBReader"),
            ],
            entitlements: .file(path: .relativeToManifest(appEntitlements)),
            dependencies: [
                .project(target: "RootFeature", path: .relativeToRoot("AmgiFeatures")),
                .project(target: "IntentsFeature", path: .relativeToRoot("AmgiFeatures")),
                .sdk(name: "WidgetKit", type: .framework),
                .target(name: "AmgiWidget"),
            ],
            settings: .settings(base: cxxSettings.merging([
                // Our own icon (Together.appiconset). Amgi's icons stay available as alternates.
                "ASSETCATALOG_COMPILER_APPICON_NAME": "Together",
                "ASSETCATALOG_COMPILER_ALTERNATE_APPICON_NAMES[sdk=iphone*]": "Handwritten DeepTeal Midnight Celadon Persimmon",
                "APP_DISPLAY_NAME": .string(AppIdentity.displayName),
                "TOGETHER_API_URL": .string(AppIdentity.togetherAPIURL),
            ]) { _, value in value })
        ),
        .target(
            name: "AmgiWidget",
            destinations: .iOS,
            product: .appExtension,
            bundleId: AppIdentity.app + ".widget",
            deploymentTargets: .iOS("18.0"),
            infoPlist: .file(path: "Sources/Widgets/Info.plist"),
            sources: ["Sources/Widgets/**"],
            entitlements: .file(path: .relativeToManifest(widgetEntitlements)),
            dependencies: [
                .project(target: "WidgetFeature", path: .relativeToRoot("AmgiFeatures")),
                .sdk(name: "WidgetKit", type: .framework),
                .sdk(name: "SwiftUI", type: .framework),
            ],
            settings: .settings(base: ["APP_DISPLAY_NAME": .string(AppIdentity.displayName)])
        ),
        .target(
            name: "AmgiWatchApp",
            destinations: [.appleWatch],
            product: .app,
            bundleId: AppIdentity.app + ".watch",
            deploymentTargets: .watchOS("11.0"),
            infoPlist: .extendingDefault(with: [
                "CFBundleDisplayName": .string(AppIdentity.displayName),
                "CFBundleShortVersionString": "$(MARKETING_VERSION)",
                "CFBundleVersion": "$(CURRENT_PROJECT_VERSION)",
                "WKCompanionAppBundleIdentifier": .string(AppIdentity.app),
            ]),
            sources: ["Sources/Watch/**"],
            dependencies: [
                .project(target: "AnkiKit", path: .relativeToRoot(".")),
                .project(target: "Theme", path: .relativeToRoot("AmgiUI")),
                .project(target: "UI", path: .relativeToRoot("AmgiUI")),
                .project(target: "AnkiServices", path: .relativeToRoot(".")),
                .project(target: "AnkiClients", path: .relativeToRoot(".")),
                .project(target: "AnkiSync", path: .relativeToRoot(".")),
                .project(target: "AnkiBackend", path: .relativeToRoot(".")),
                .project(target: "AmgiCardWeb", path: .relativeToRoot(".")),
                .project(target: "AppCore", path: .relativeToRoot("AmgiFeatures")),
                .project(target: "StatsCharts", path: .relativeToRoot("AmgiFeatures")),
                .project(target: "ReviewCore", path: .relativeToRoot("AmgiFeatures")),
                .project(target: "WatchFeature", path: .relativeToRoot("AmgiFeatures")),
                .external(name: "SwiftNavigation"),
                .external(name: "Sharing"),
            ],
            settings: .settings(base: [
                "ASSETCATALOG_COMPILER_APPICON_NAME": "AppIcon",
                "SKIP_INSTALL": "YES",
            ])
        ),
        .target(
            name: "AmgiAppTests",
            destinations: .iOS,
            product: .unitTests,
            bundleId: AppIdentity.id("AmgiAppTests"),
            deploymentTargets: .iOS("18.0"),
            sources: ["Tests/AmgiAppTests/**"],
            resources: ["Tests/AmgiAppTests/*.mp3", "Tests/AmgiAppTests/*.zip"],
            dependencies: [.target(name: "AmgiApp")],
            settings: .settings(base: cxxSettings)
        ),
        .target(
            name: "AmgiAppUITests",
            destinations: .iOS,
            product: .uiTests,
            bundleId: AppIdentity.id("AmgiAppUITests"),
            deploymentTargets: .iOS("18.0"),
            sources: ["Tests/AmgiAppUITests/**"],
            dependencies: [.target(name: "AmgiApp")]
        ),
    ],
    schemes: [
        .scheme(
            name: "AmgiWatchApp",
            buildAction: .buildAction(targets: ["AmgiWatchApp"]),
            runAction: .runAction(configuration: .debug),
            archiveAction: .archiveAction(configuration: .release),
            profileAction: .profileAction(configuration: .release),
            analyzeAction: .analyzeAction(configuration: .debug)
        ),
    ],
    resourceSynthesizers: []
)
