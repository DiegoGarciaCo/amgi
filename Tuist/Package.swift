// swift-tools-version: 6.2
import PackageDescription

#if TUIST
import ProjectDescription

// Several packages still declare iOS 13 / macOS 10.15, below the floor the
// current SDK accepts, which fails the build. Raise every dependency target to
// the oldest supported version; the app's own targets require iOS 18 anyway.
let packageSettings = PackageSettings(
    baseSettings: .settings(base: [
        "IPHONEOS_DEPLOYMENT_TARGET": "15.0",
        "MACOSX_DEPLOYMENT_TARGET": "12.0",
        "WATCHOS_DEPLOYMENT_TARGET": "8.0",
    ])
)
#endif

// Local modules have their own Project.swift; only remote dependencies live here.
let package = Package(
    name: "AmgiDependencies",
    dependencies: [
        .package(url: "https://github.com/tadija/AEXML", from: "4.7.0"),
        .package(url: "https://github.com/ZipArchive/ZipArchive", from: "2.6.0"),
        .package(url: "https://github.com/Manhhao/hoshidicts.git", revision: "e70589d33b6b346663278383b422e41f1ed05f3c"),
        .package(url: "https://github.com/pointfreeco/swift-dependencies", from: "1.0.0"),
        .package(url: "https://github.com/pointfreeco/swift-navigation", from: "2.0.0"),
        .package(url: "https://github.com/pointfreeco/swift-sharing", from: "2.0.0"),
        .package(url: "https://github.com/pointfreeco/swift-case-paths", from: "1.0.0"),
        .package(url: "https://github.com/apple/swift-log.git", from: "1.0.0"),
        .package(url: "https://github.com/apple/swift-protobuf.git", from: "1.28.0"),
    ]
)
