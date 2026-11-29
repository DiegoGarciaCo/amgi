//
//  AppBrand.swift
//  AppCore
//
//  The app's display name, for text that mentions it. Set once in
//  Tuist/ProjectDescriptionHelpers/AppIdentity.swift (Info.plist reads it as
//  $(APP_DISPLAY_NAME)), so a rebrand never means hunting for strings.
//

import Foundation

public enum AppBrand {
    /// "Study Together" in the app and the widget (each reads its own Info.plist,
    /// and both are set from the same build setting).
    public static var name: String {
        (Bundle.main.object(forInfoDictionaryKey: "CFBundleDisplayName") as? String)
            .flatMap { $0.isEmpty || $0.hasPrefix("$(") ? nil : $0 } ?? "Study Together"
    }

    /// Where the complete source of this build lives (AGPL-3.0 §6).
    public static let sourceURL = "github.com/DiegoGarciaCo/amgi"
}
